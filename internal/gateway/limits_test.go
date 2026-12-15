package gateway

import (
	"net/netip"
	"qingdun/internal/domain"
	"testing"
)

func TestCCWindow(t *testing.T) {
	l := NewLimits(nil, nil)
	defer l.Close()
	c := domain.Feature{Path: "/store", Mode: "block", Dimension: "path", Secs: 60, Count: 2}
	s := &Site{Site: domain.Site{ID: "s1", Rate: "off", Extras: map[string]domain.Feature{"cc": c}}}
	ip := netip.MustParseAddr("192.0.2.2")
	run := func(path string, at int64) int { return l.Check(s, ip, path, "", &domain.Event{Time: at}) }
	if run("/store", 1) != 0 || run("/store", 2) != 0 || run("/store", 3) != 429 || run("/store/other", 4) != 0 || run("/store", 60001) != 0 {
		t.Fatal("window or path isolation")
	}
	if _, err := Network("0.0.0.0/0", ip); err == nil {
		t.Fatal("wildcard")
	}
	if _, err := Network("192.0.2.0/24", ip); err == nil {
		t.Fatal("trusted proxy included")
	}
	if _, err := Network("2001:db8::/64", ip); err != nil {
		t.Error(err)
	}
}

func TestRateBurstAndRefill(t *testing.T) {
	for _, mode := range []string{"observe", "block"} {
		t.Run(mode, func(t *testing.T) {
			l := NewLimits(nil, nil)
			defer l.Close()
			s := &Site{Site: domain.Site{ID: "s1", Mode: "observe", Rate: mode, Speed: 1, Burst: 60}}
			ip := netip.MustParseAddr("192.0.2.7")
			check := func(at int64, route string, over bool) {
				t.Helper()
				d := domain.Event{Time: at, Route: route}
				want, result := 0, "within"
				if over {
					result = "would_limit"
					if mode == "block" {
						want, result = 429, "limited"
					}
				}
				if got := l.Check(s, ip, "/", "", &d); got != want || d.RateResult != result {
					t.Fatalf("%dms %s: got %d %s, want %d %s", at, route, got, d.RateResult, want, result)
				}
			}
			for i := 0; i < s.Burst; i++ {
				check(1000, "default", false)
			}
			check(1000, "default", true)
			check(1000, "other", false)
			check(1999, "default", true)
			check(2000, "default", false)
			check(2000, "default", true)
		})
	}
}

func TestIndependentModes(t *testing.T) {
	ip := netip.MustParseAddr("192.0.2.7")
	for _, rate := range []string{"off", "observe", "block"} {
		l := NewLimits(nil, nil)
		s := &Site{Site: domain.Site{ID: "s1", Rate: rate, Speed: 1, Burst: 1}}
		for i, mode := range []string{"block", "observe", "block"} {
			d := domain.Event{Mode: mode, Rate: rate, Route: "default", Time: int64(100 + i)}
			got := l.Check(s, ip, "/login", "", &d)
			want := 0
			if i > 0 && rate == "block" {
				want = 429
			}
			if got != want || i > 0 && rate == "observe" && d.RateResult != "would_limit" || rate == "off" && d.RateResult != "off" {
				t.Errorf("mode %s rate %s iteration %d got %d (%s)", mode, rate, i, got, d.RateResult)
			}
		}
		l.Close()
	}
}
