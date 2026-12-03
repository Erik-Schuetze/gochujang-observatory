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

func TestReplicaFreshness(t *testing.T) {
	now := time.Now().UTC()
	sync := &gochu.Sync{
		Mode: "replica", Available: true, GenerationID: "g-0000000042-3f9a1c0b77de54aa",
		Sequence: 42, SnapshotCreatedAt: now.Add(-2 * time.Minute).Format(time.RFC3339),
		ReceivedAt: now.Add(-1 * time.Minute).Format(time.RFC3339), AgeSeconds: 60,
	}
	f := FreshnessWith(cache.Meta{Source: "live", FetchedAt: now}, sync)
	if !f.IsReplica || f.Label != "Data synced" || !strings.Contains(f.Detail, "Last successful sync") {
		t.Fatalf("replica freshness=%+v", f)
	}
	if f.Class != "replica" {
		t.Fatalf("class=%q", f.Class)
	}

	stale := *sync
	stale.Stale = true
	f = FreshnessWith(cache.Meta{Source: "live", FetchedAt: now}, &stale)
	if f.Label != "Sync stale" || f.Class != "replica-stale" {
		t.Fatalf("stale freshness=%+v", f)
	}

	unavailable := *sync
	unavailable.Available = false
	f = FreshnessWith(cache.Meta{Source: "live", FetchedAt: now}, &unavailable)
	if f.Label != "No snapshot yet" {
		t.Fatalf("unavailable freshness=%+v", f)
	}

	// No sync metadata means live mode is untouched.
	if f := FreshnessWith(cache.Meta{Source: "live", FetchedAt: now}, nil); f.IsReplica {
		t.Fatal("live mode incorrectly marked replica")
	}
}

func TestReplicaOpsNeverActive(t *testing.T) {
	now := time.Now().UTC()
	sync := &gochu.Sync{
		Mode: "replica", Available: true, Sequence: 42,
		ReceivedAt: now.Add(-30 * time.Second).Format(time.RFC3339), AgeSeconds: 30,
	}
	// A stale "running" session in the replicated data must never be rendered as
	// currently running.
	current := &gochu.Current{
		Mode: "replica", Sync: sync,
		Session:      &gochu.Session{ID: "S-8d98db3edf1ba5ba", Status: "running"},
		StatusExport: gochu.StatusExport{GeneratedAt: now.Add(-10 * time.Minute).Format(time.RFC3339), Stale: true},
	}
	health := &gochu.Health{Mode: "replica", Sync: sync, Gochu: gochu.HealthGochu{
		State: "unknown", Reachability: "unknown",
		LastReportedState: "running", LastReportedAt: now.Add(-10 * time.Minute).Format(time.RFC3339),
		Session: current.Session,
	}}
	fresh := FreshnessWith(cache.Meta{Source: "live", FetchedAt: now}, sync)
	ops := BuildOps(health, current, fresh)
	if ops.Active || ops.Code != "replicated" {
		t.Fatalf("replica ops should never be active: %+v", ops)
	}
	if !strings.Contains(ops.Detail, "Last known Gochu state: running") {
		t.Fatalf("detail=%q", ops.Detail)
	}

	stale := *sync
	stale.Stale = true
	fresh = FreshnessWith(cache.Meta{Source: "live", FetchedAt: now}, &stale)
	ops = BuildOps(health, current, fresh)
	if ops.Code != "replication-stale" || ops.Active || strings.Contains(ops.Detail, "is running now") {
		t.Fatalf("stale replica ops=%+v", ops)
	}

	ops = BuildOps(health, current, FreshnessWith(cache.Meta{Source: "cached", FetchedAt: now}, sync))
	if ops.Active || !strings.Contains(ops.Detail, "in-cluster API is unreachable") {
		t.Fatalf("cached replica ops=%+v", ops)
	}
}

func TestHomeExhibitionExcludesPlumbingAndBookkeeping(t *testing.T) {
	realSession := "S-1111111111111111"
	mockSession := "S-2222222222222222"
	sessions := map[string]gochu.Session{
		realSession: {ID: realSession, Provenance: "real"},
		mockSession: {ID: mockSession, Provenance: "mock"},
	}
	episodes := []gochu.Episode{
		{ID: "EP-real", SessionID: &realSession, Title: "Closed a question", Outcome: ended("Resolved."), Tags: []string{"synthetic"}},
		{ID: "EP-mock", SessionID: &mockSession, Title: "Mock loop", Outcome: ended("plumbing-validated"), Tags: []string{"mock", "harness-test"}},
		{ID: "EP-harness", SessionID: &realSession, Title: "Session without accepted checkpoint", Outcome: ended("incomplete"), Tags: []string{"harness-generated", "no-checkpoint"}},
	}
	exhibition := homeExhibition(episodes, nil, sessions)
	if len(exhibition) != 1 || exhibition[0].ID != "EP-real" {
		t.Fatalf("exhibition=%+v", exhibition)
	}

	notes := []gochu.Note{
		{ID: "N-real", SessionID: &realSession, CreatedAt: "2026-12-03T20:00:00+00:00", Text: "A research note."},
		{ID: "N-mock", SessionID: &mockSession, CreatedAt: "2026-12-03T20:01:00+00:00", Text: "A plumbing note."},
	}
	notebook := homeNotebook(episodes, notes, nil, sessions, exhibition)
	if len(notebook) != 1 || notebook[0].ID != "N-real" {
		t.Fatalf("notebook=%+v", notebook)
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
	if !strings.Contains(buf.String(), "No open investigations yet.") {
		t.Fatalf("empty home did not render honestly: %s", buf.String()[:200])
	}
}
