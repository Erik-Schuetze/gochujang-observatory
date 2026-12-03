package web

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/config"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochu"
)

func ended(s string) *string { return &s }

func TestFreshnessCached(t *testing.T) {
	f := Freshness(cache.Meta{
		Source:    "cached",
		FetchedAt: time.Now().Add(-2 * time.Minute),
		Err:       &gochu.OfflineError{Err: io.EOF},
	})
	if !f.IsCached || f.IsLive {
		t.Fatalf("freshness=%+v", f)
	}
	if !strings.Contains(f.Detail, "unreachable") {
		t.Fatalf("detail=%q", f.Detail)
	}
}

func TestBuildOpsStates(t *testing.T) {
	h := &gochu.Health{Gochu: gochu.HealthGochu{
		State:        "thinking",
		Session:      &gochu.Session{ID: "S-8d98db3edf1ba5ba", Status: "thinking", StartedAt: "2026-12-03T16:00:00+00:00"},
		StatusExport: gochu.StatusExport{GeneratedAt: "2026-12-03T16:01:00+00:00"},
	}}
	ops := BuildOps(h, nil, FreshnessView{Source: "live"})
	if ops.Code != "active" || !ops.Active {
		t.Fatalf("active ops=%+v", ops)
	}

	h.Gochu.Session.EndedAt = ended("2026-12-03T16:02:00+00:00")
	h.Gochu.Session.Status = "budget_exhausted"
	ops = BuildOps(h, nil, FreshnessView{Source: "live"})
	if ops.Code != "idle" {
		t.Fatalf("idle ops=%+v", ops)
	}

	h.Gochu.StatusExport.Stale = true
	ops = BuildOps(h, nil, FreshnessView{Source: "live"})
	if ops.Code != "stale" {
		t.Fatalf("stale ops=%+v", ops)
	}

	ops = BuildOps(nil, nil, Freshness(cache.Meta{Source: "cached"}))
	if ops.Code != "unreachable" {
		t.Fatalf("cached ops=%+v", ops)
	}
}

func TestProbePoints(t *testing.T) {
	mk := func(id, sid string, x, y, y1, y2 float64) gochu.Observation {
		p, _ := json.Marshal(map[string]float64{"x": x, "y": y})
		f, _ := json.Marshal(map[string]float64{"y1": y1, "y2": y2})
		s := sid
		return gochu.Observation{ID: id, SessionID: &s, World: "synthetic", Action: "probe", Params: p, Features: f}
	}
	points, series := probePoints([]gochu.Observation{
		mk("OBS-0000000000000001", "S-1111111111111111", 0, 0, 0.1, 0.2),
		mk("OBS-0000000000000002", "S-1111111111111111", 1, 0, 1.1, 0.4),
	})
	if len(points) != 2 || len(series) != 1 || series[0].Class != "probe-dot-a" {
		t.Fatalf("points=%d series=%+v", len(points), series)
	}
}

func TestArtifactContentSafety(t *testing.T) {
	cases := map[string]bool{
		"image/png":                true,
		"image/jpeg; charset=x":    true,
		"text/plain":               true,
		"application/json":         true,
		"image/svg+xml":            false,
		"text/html":                false,
		"application/javascript":   false,
		"application/octet-stream": false,
	}
	for ct, want := range cases {
		if got := inlineSafe(ct); got != want {
			t.Errorf("inlineSafe(%q)=%v want %v", ct, got, want)
		}
	}
	if n, ok := parseContentLength("1234"); !ok || n != 1234 {
		t.Fatalf("parseContentLength: %d %v", n, ok)
	}
	if _, ok := parseContentLength("12x"); ok {
		t.Fatal("invalid content length accepted")
	}
}

func TestTextHelpers(t *testing.T) {
	if got := AfterFirstLine("first\nsecond line"); got != "second line" {
		t.Fatalf("after first line=%q", got)
	}
	if got := AfterFirstLine("only one line"); got != "" {
		t.Fatalf("after first line=%q", got)
	}
	if got := shortID("Q-34b113faab99b166"); got != "Q-34b1…b166" {
		t.Fatalf("shortID=%q", got)
	}
}

func TestTemplatesParseAndHomeRendersEmpty(t *testing.T) {
	u, _ := url.Parse("http://127.0.0.1:1/v1")
	client, err := gochu.New(gochu.Options{BaseURL: u, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	store := cache.New(t.TempDir(), log)
	srv, err := New(config.Config{Version: "test", Commit: "abc", PublicURL: "http://localhost:8090", Addr: ":0", StartedAt: time.Now()}, client, store, log)
	if err != nil {
		t.Fatalf("template parse: %v", err)
	}
	base := newBase("/", "test", "desc", "test", "abc", "test")
	var buf bytes.Buffer
	if err := srv.templates.ExecuteTemplate(&buf, "home", HomePage{Base: base}); err != nil {
		t.Fatalf("render home: %v", err)
	}
	if !strings.Contains(buf.String(), "No open investigation yet.") {
		t.Fatalf("empty home did not render honestly: %s", buf.String()[:200])
	}
}
