package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"qingdun/internal/storage/sqlite"
)

func TestReleaseOrder(t *testing.T) {
	for _, p := range []struct {
		next, old string
		newer     bool
	}{
		{"v0.2-dev.10", "v0.2-dev.9", true}, {"v0.2-dev.1", "v0.2-dev", true},
		{"v0.2-dev.1", "v0.2-dev.2", false}, {"v0.2.0", "v0.2-dev.2", true},
		{"v0.3-dev.1", "v0.2.0", false}, {"v0.2.3", "v0.2.3", false},
		{"v1.0.0", "v0.9.99", true}, {"../test", "v0.2-dev", false},
	} {
		if Newer(p.next, p.old) != p.newer {
			t.Error(p)
		}
	}
	if !tagRE.MatchString(Version) {
		t.Fatal(Version)
	}
	if sqlite.Schema() != "7/3" {
		t.Fatal("review automatic upgrade compatibility before changing the database schema")
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTrustedDownload(t *testing.T) {
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	for _, file := range []string{"qingdun/" + hostMember(), "../../outside"} {
		w, err := z.Create(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(w, "test"); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	release := Release{"v0.2-dev.11", fmt.Sprintf("%x", sha256.Sum256(archive.Bytes())), int64(archive.Len()), 7, 3}
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	t.Setenv("QD_GITHUB_PROXY", "")
	damaged := false
	http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
		var b []byte
		switch r.URL.String() {
		case manifestURL:
			b, _ = json.Marshal(release)
		case "https://github.com/caizhongrui/qingdun-waf/releases/download/v0.2-dev.11/qingdun-waf.zip":
			b = bytes.Clone(archive.Bytes())
			if damaged {
				b[0] ^= 1
			}
		default:
			t.Fatalf("unexpected address %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b)), Header: make(http.Header)}, nil
	})
	dir := t.TempDir()
	latest, err := Latest(context.Background())
	if err != nil || latest != release || !latest.Compatible() {
		t.Fatal(latest, err)
	}
	file, err := latest.download(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "program")
	if err = extract(file, map[string]string{hostMember(): target}); err != nil {
		t.Fatal(err)
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 2 {
		t.Fatal("unexpected archive members extracted")
	}
	damaged = true
	if _, err = latest.download(context.Background(), dir); err == nil {
		t.Fatal("accepted a damaged release")
	}
	release.Config++
	if release.Compatible() {
		t.Fatal("accepted incompatible database")
	}
	release.Version = "v0.2-dev.2/../../bad"
	if _, err = Latest(context.Background()); err == nil {
		t.Fatal("unsafe release tag")
	}
}

func TestSwitchRecovery(t *testing.T) {
	for _, failure := range []string{"backup", "start", "none"} {
		t.Run(failure, func(t *testing.T) {
			dir := t.TempDir()
			file := func(name, value string) string {
				p := filepath.Join(dir, name)
				if err := os.WriteFile(p, []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
				return p
			}
			old, env := file("waf", "old"), file(".env", "old-env")
			started, stopped := 0, 0
			problem := errors.New("fixture")
			plan := switchPlan{
				files: []replacement{{old, file("next", "next"), 0755}, {env, file("new-env", "updated"), 0600}},
				stop:  func() error { stopped++; return nil },
				backup: func(string) error {
					if failure == "backup" {
						return problem
					}
					return nil
				},
				start: func(new bool) error {
					started++
					if new && failure == "start" {
						return problem
					}
					return nil
				},
			}
			err := plan.apply(t.TempDir())
			app, _ := os.ReadFile(old)
			settings, _ := os.ReadFile(env)
			if failure == "none" {
				if err != nil || string(app) != "next" || string(settings) != "updated" || started != 1 || stopped != 1 {
					t.Fatal(err)
				}
			} else if !errors.Is(err, problem) || string(app) != "old" || string(settings) != "old-env" || started != stopped {
				t.Fatal("rollback failed", err)
			}
		})
	}
}

func TestNoAutomaticUpgradeWithLocalOverrides(t *testing.T) {
	for _, args := range [][]string{{"--scheduled", "--docker"}, {"--scheduled", "--from-installer"}, {"--scheduled", "--bundle=x", "--sha256=y"}, {"--bundle=only"}} {
		if err := Run(args); err == nil || !strings.Contains(err.Error(), "参数") {
			t.Fatal(args, err)
		}
	}
	if _, err := readState(func(...string) (string, error) { return "目标 R2 · 运行 R1 · 稳定 R1", nil }); err == nil {
		t.Fatal("accepted pending state")
	}
}
