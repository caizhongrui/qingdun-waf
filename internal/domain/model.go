// Package domain defines the versioned site document shared with the console.
package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/url"
	"strconv"
	"strings"
)

func ID() string { return rand.Text() }
func Hash(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

type Document struct {
	Sites []Site `json:"sites"`
	Plans []Plan `json:"plans"`
}
type Site struct {
	ID       string             `json:"id"`
	Host     string             `json:"host"`
	Kind     string             `json:"kind"`
	Entry    string             `json:"entry"`
	Origin   string             `json:"origin"`
	Docker   bool               `json:"docker,omitempty"`
	Proxy    string             `json:"proxy"`
	Cert     string             `json:"cert,omitempty"`
	Mode     string             `json:"mode"`
	Rate     string             `json:"rate"`
	Speed    int                `json:"speed"`
	Burst    int                `json:"burst"`
	Limit    int                `json:"limit"`
	Methods  []string           `json:"methods"`
	Routes   []Route            `json:"routes"`
	Builtin  []string           `json:"builtinIds"`
	IPPolicy IPPolicy           `json:"ipPolicy"`
	Extras   map[string]Feature `json:"extras,omitempty"`
}

// DockerAccess is operational state, separate from immutable rule releases.
type DockerAccess struct {
	Paused   bool  `json:"paused"`
	Revision int64 `json:"revision"`
}

func (s Site) DockerService() string {
	if !s.Docker {
		return ""
	}
	u, err := url.Parse(s.Origin)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}
func (s Site) Media() []string {
	if s.Kind == "JSON API" {
		return []string{"application/json"}
	}
	return []string{"application/json", "application/x-www-form-urlencoded"}
}
func (s Site) Format() string {
	if s.Kind == "JSON API" {
		return "json"
	}
	return "html"
}

// Plugin sites never create an upstream connection.
func (s Site) Plugin() bool {
	switch s.Entry {
	case "nginx", "openresty", "traefik", "envoy", "haproxy":
		return true
	}
	return false
}

// Plugins and the legacy HTTP proxy share a trusted ingress port.
func (s Site) Listener() string {
	if s.Plugin() {
		return "proxy"
	}
	return s.Entry
}
func (s Site) Addr(bind string, https, proxy int) string {
	p := proxy
	if s.Entry == "direct" {
		p = https
	}
	return net.JoinHostPort(bind, strconv.Itoa(p))
}

type Route struct {
	Path    string   `json:"path"`
	Limit   int      `json:"limit"`
	Methods []string `json:"methods"`
}

func (r Route) ID() string {
	if r.Path == "" {
		return "default"
	}
	return "rt-" + Hash(r.Path)[:20]
}

type Plan struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Desc       string   `json:"desc"`
	Enabled    bool     `json:"enabled"`
	Paused     []string `json:"paused,omitempty"`
	Local      string   `json:"localFor,omitempty"`
	AutoPaused bool     `json:"autoPaused,omitempty"`
	Bind       []string `json:"bind"`
	Rules      []Rule   `json:"rules"`
}
type Rule struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Action  string `json:"action"`
	Method  string `json:"method"`
	PathOp  string `json:"pathOp"`
	Path    string `json:"path"`
	Logic   string `json:"logic,omitempty"`
	Condition
	Conditions []Condition `json:"conditions,omitempty"`
}
type Condition struct {
	Source string `json:"source"`
	Op     string `json:"op,omitempty"`
	Key    string `json:"key,omitempty"`
	Value  string `json:"value,omitempty"`
	Ignore bool   `json:"ignoreCase,omitempty"`
	Group  string `json:"group,omitempty"`
	Rule   string `json:"rule,omitempty"`
	Words  string `json:"words,omitempty"`
}
type IPPolicy struct {
	Allow []Allow `json:"allow"`
	Auto  Auto    `json:"auto"`
}
type Allow struct {
	IP     string `json:"ip"`
	Reason string `json:"reason"`
}
type Auto struct {
	Enabled bool   `json:"enabled"`
	Span    string `json:"span"`
	Hits    int    `json:"hits"`
	Minutes string `json:"minutes"`
}
type Ban struct {
	ID      string `json:"id"`
	Site    string `json:"site"`
	IP      string `json:"ip"`
	Reason  string `json:"reason"`
	Start   int64  `json:"start"`
	Until   int64  `json:"until"`
	Ended   int64  `json:"ended,omitempty"`
	Auto    bool   `json:"auto"`
	Minutes string `json:"minutes"`
}
type Feature struct {
	Mode      string `json:"mode"`
	Count     int    `json:"count"`
	Secs      int    `json:"secs"`
	Dimension string `json:"dimension"`
	Path      string `json:"path"`
}

func Prefix(p, sub string) bool {
	return p == sub || strings.HasPrefix(p, strings.TrimSuffix(sub, "/")+"/")
}

type Finding struct {
	Field  string `json:"field,omitempty"`
	Source string `json:"source,omitempty"`
	Code   string `json:"code"`
	Rule   string `json:"rule"`
	Phase  int    `json:"phase"`
}
type Event struct {
	Grants     []string  `json:"grants,omitempty"`
	ID         string    `json:"id"`
	Time       int64     `json:"time"`
	Rev        int64     `json:"rev"`
	Site       string    `json:"site"`
	Route      string    `json:"route"`
	Method     string    `json:"method"`
	Media      string    `json:"media"`
	Client     string    `json:"client"`
	SourceIP   string    `json:"sourceIp,omitempty"`
	Hash       string    `json:"hash"`
	Mode       string    `json:"mode"`
	Rate       string    `json:"rate"`
	RateResult string    `json:"rateResult"`
	Hard       string    `json:"hard"`
	Coverage   string    `json:"coverage"`
	Stage      string    `json:"stage"`
	Advice     string    `json:"advice"`
	Action     string    `json:"action"`
	Local      int       `json:"local"`
	Origin     int       `json:"origin"`
	Sent       int       `json:"sent"`
	Outcome    string    `json:"outcome"`
	Reason     string    `json:"reason"`
	Duration   int64     `json:"durationUs"`
	Inspect    int64     `json:"inspectUs"`
	Body       int       `json:"bytes"`
	Score      *int      `json:"score"`
	Interrupt  int       `json:"interrupt"`
	Findings   []Finding `json:"findings"`
}
type Options struct {
	Docker              bool
	AdminBind           string
	AdminHost           string
	AdminCert           string `json:"-"`
	AdminKey            string `json:"-"`
	Bind                string
	HTTPS, Proxy, Admin int
}

type Grant struct {
	ID, Kind, Site, Host, Route, Path, Reason, Owner, Case, Method, Media, Field, Source, Rule, Validation string
	Start, Until, Basis                                                                                    int64
	Included, Revoked                                                                                      bool
}

func (g Grant) Active(at int64) bool {
	return g.Included && !g.Revoked && at >= g.Start && at < g.Until
}
func Excludable(id string) bool { return id == "941100" || id == "942100" || id == "944130" }

type Proposal struct {
	Kind, Site, Case, Revoke, Sample string
	Minutes                          int
}
