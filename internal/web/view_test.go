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
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

func ended(s string) *string { return &s }

func TestFreshnessCached(t *testing.T) {
	f := Freshness(cache.Meta{
		Source:    "cached",
		FetchedAt: time.Now().Add(-2 * time.Minute),
		Err:       &gochujang.OfflineError{Err: io.EOF},
	})
	if !f.IsCached || f.IsLive {
		t.Fatalf("freshness=%+v", f)
	}
	if !strings.Contains(f.Detail, "unreachable") {
		t.Fatalf("detail=%q", f.Detail)
	}
}

func TestBuildOpsStates(t *testing.T) {
	h := &gochujang.Health{Gochujang: gochujang.HealthGochujang{
		State:        "thinking",
		Session:      &gochujang.Session{ID: "S-8d98db3edf1ba5ba", Status: "thinking", StartedAt: "2026-12-03T16:00:00+00:00"},
		StatusExport: gochujang.StatusExport{GeneratedAt: "2026-12-03T16:01:00+00:00"},
	}}
	ops := BuildOps(h, nil, FreshnessView{Source: "live"})
	if ops.Code != "active" || !ops.Active {
		t.Fatalf("active ops=%+v", ops)
	}

	h.Gochujang.Session.EndedAt = ended("2026-12-03T16:02:00+00:00")
	h.Gochujang.Session.Status = "budget_exhausted"
	ops = BuildOps(h, nil, FreshnessView{Source: "live"})
	if ops.Code != "idle" {
		t.Fatalf("idle ops=%+v", ops)
	}

	h.Gochujang.StatusExport.Stale = true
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
	sync := &gochujang.Sync{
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
	sync := &gochujang.Sync{
		Mode: "replica", Available: true, Sequence: 42,
		ReceivedAt: now.Add(-30 * time.Second).Format(time.RFC3339), AgeSeconds: 30,
	}
	// A stale "running" session in the replicated data must never be rendered as
	// currently running.
	current := &gochujang.Current{
		Mode: "replica", Sync: sync,
		Session:      &gochujang.Session{ID: "S-8d98db3edf1ba5ba", Status: "running"},
		StatusExport: gochujang.StatusExport{GeneratedAt: now.Add(-10 * time.Minute).Format(time.RFC3339), Stale: true},
	}
	health := &gochujang.Health{Mode: "replica", Sync: sync, Gochujang: gochujang.HealthGochujang{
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
	sessions := map[string]gochujang.Session{
		realSession: {ID: realSession, Provenance: "real"},
		mockSession: {ID: mockSession, Provenance: "mock"},
	}
	episodes := []gochujang.Episode{
		{ID: "EP-real", SessionID: &realSession, Title: "Closed a question", Outcome: ended("Resolved."), Tags: []string{"synthetic"}},
		{ID: "EP-mock", SessionID: &mockSession, Title: "Mock loop", Outcome: ended("plumbing-validated"), Tags: []string{"mock", "harness-test"}},
		{ID: "EP-harness", SessionID: &realSession, Title: "Session without accepted checkpoint", Outcome: ended("incomplete"), Tags: []string{"harness-generated", "no-checkpoint"}},
	}
	exhibition := homeExhibition(episodes, nil, sessions)
	if len(exhibition) != 1 || exhibition[0].ID != "EP-real" {
		t.Fatalf("exhibition=%+v", exhibition)
	}

	notes := []gochujang.Note{
		{ID: "N-real", SessionID: &realSession, CreatedAt: "2026-12-03T20:00:00+00:00", Text: "A research note."},
		{ID: "N-mock", SessionID: &mockSession, CreatedAt: "2026-12-03T20:01:00+00:00", Text: "A plumbing note."},
	}
	notebook := homeNotebook(episodes, notes, nil, sessions, exhibition)
	if len(notebook) != 1 || notebook[0].ID != "N-real" {
		t.Fatalf("notebook=%+v", notebook)
	}
}

func TestProbePoints(t *testing.T) {
	mk := func(id, sid string, x, y, y1, y2 float64) gochujang.Observation {
		p, _ := json.Marshal(map[string]float64{"x": x, "y": y})
		f, _ := json.Marshal(map[string]float64{"y1": y1, "y2": y2})
		s := sid
		return gochujang.Observation{ID: id, SessionID: &s, World: "synthetic", Action: "probe", Params: p, Features: f}
	}
	points, series := probePoints([]gochujang.Observation{
		mk("OBS-0000000000000001", "S-1111111111111111", 0, 0, 0.1, 0.2),
		mk("OBS-0000000000000002", "S-1111111111111111", 1, 0, 1.1, 0.4),
	})
	if len(points) != 2 || len(series) != 1 || series[0].Class != "probe-dot-a" {
		t.Fatalf("points=%d series=%+v", len(points), series)
	}
}

func TestObservationSchemaV2AndLegacy(t *testing.T) {
	v2 := `{"object":"observation","id":"OBS-0000000000000001","world":"web","action":"search","content":"Title: Example",
		"requested_url":"https://example.org/start","final_url":"https://example.org/final","retrieved_at":"2026-12-03T17:00:00+00:00",
		"http_status":200,"content_type":"text/html","raw_sha256":"abc",
		"sources":[{"id":1,"rank":1,"url":"https://example.org/result","title":"Result","snippet":"Snippet","engine":"searxng","retrieved_at":"2026-12-03T17:00:00+00:00"}]}`
	var o gochujang.Observation
	if err := json.Unmarshal([]byte(v2), &o); err != nil {
		t.Fatal(err)
	}
	if o.RequestedURL == nil || *o.RequestedURL != "https://example.org/start" || o.HTTPStatus == nil || *o.HTTPStatus != 200 || len(o.Sources) != 1 || o.Sources[0].Rank == nil || *o.Sources[0].Rank != 1 {
		t.Fatalf("schema v2 not decoded: %+v", o)
	}

	var legacy gochujang.Observation
	if err := json.Unmarshal([]byte(`{"id":"OBS-0000000000000002","world":"web","source":"searxng"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.FinalURL != nil || len(legacy.Sources) != 0 {
		t.Fatalf("legacy response should leave new fields empty: %+v", legacy)
	}
	view := newObservationView(legacy)
	if view.Domain != "" || len(view.Sources) != 0 {
		t.Fatalf("legacy view fabricated provenance: %+v", view)
	}
}

func TestObservationViewSafeSourceLinks(t *testing.T) {
	bad := "javascript:alert(1)"
	good := "https://example.org/result"
	req := "https://example.org/start"
	final := "HTTPS://EXAMPLE.ORG/final"
	rank := 2
	o := gochujang.Observation{
		ID: "OBS-0000000000000003", World: "web", Content: "Title: Result",
		RequestedURL: &req, FinalURL: &final,
		Sources: []gochujang.ObservationSource{
			{Rank: &rank, URL: &good, Title: &good},
			{URL: &bad, Title: &bad},
		},
	}
	v := newObservationView(o)
	if v.RequestedHref != req || v.FinalHref == "" || v.Domain != "example.org" {
		t.Fatalf("safe links/domain=%+v", v)
	}
	if len(v.Sources) != 2 || v.Sources[0].Href != good || v.Sources[1].Href != "" {
		t.Fatalf("source hrefs=%+v", v.Sources)
	}
	for _, item := range v.Provenance {
		lower := strings.ToLower(item.Href)
		if item.Href != "" && !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://") {
			t.Fatalf("unsafe href escaped: %+v", item)
		}
	}
}

func TestLifecycleAndConclusionViews(t *testing.T) {
	open := "open"
	concluded := "concluded"
	note := "residual stayed below threshold"
	thread := gochujang.Thread{
		Question: gochujang.Question{ID: "Q-1111111111111111", Status: "open"},
		Events: []gochujang.QuestionEvent{
			{ID: "QEV-0000000000000001", Event: "conclude", FromStatus: &open, ToStatus: concluded, Note: &note, CreatedAt: "2026-12-03T17:00:00+00:00"},
			{ID: "QEV-0000000000000002", Event: "reopen", FromStatus: &concluded, ToStatus: open, CreatedAt: "2026-12-03T18:00:00+00:00"},
		},
		Conclusions: []gochujang.QuestionEvent{
			{ID: "QEV-0000000000000001", Event: "conclude", ToStatus: concluded, Note: &note},
		},
	}
	timeline := lifecycleEvents(thread)
	if len(timeline) != 2 || timeline[0].EventLabel != "conclude" || timeline[1].EventLabel != "reopen" || !timeline[0].HasTransition {
		t.Fatalf("timeline=%+v", timeline)
	}
	conclusions := conclusionEvents(thread)
	if len(conclusions) != 1 || conclusions[0].Text != note {
		t.Fatalf("conclusions=%+v", conclusions)
	}
	if msg := conclusionStatusNote(thread.Question, &conclusions[0]); !strings.Contains(msg, "still says open") {
		t.Fatalf("status note did not keep canonical status authoritative: %q", msg)
	}
}

func TestSharedPredictionViewResolutionProvenance(t *testing.T) {
	kind := "observation"
	id := "OBS-0000000000000001"
	session := "S-1111111111111111"
	note := "resolved against the cited draw"
	p := gochujang.Prediction{
		ID: "PRED-0000000000000001", Resolved: true, ResolvedByKind: &kind, ResolvedByID: &id,
		ResolvedSessionID: &session, ResolutionNote: &note, ExperimentIDs: []string{"EXP-0000000000000001"},
	}
	v := newPredictionView(p)
	if !v.Resolved || v.ResolvedByHref != "/observations/"+id || v.ResolvedSessionHref != "/sessions/"+session || !v.Preregistered || v.ResolutionNote != note {
		t.Fatalf("prediction view=%+v", v)
	}
	unresolved := newPredictionView(gochujang.Prediction{ID: "PRED-0000000000000002", ResolutionNote: &note})
	if unresolved.Resolved || unresolved.Resolution != "unresolved" || unresolved.ResolutionNote != "" {
		t.Fatalf("unresolved prose was treated as resolution: %+v", unresolved)
	}
}

func TestArtifactViewRecordedProvenance(t *testing.T) {
	ct, source := "application/json", "experiment_output"
	step := int64(42)
	s := &Server{}
	v := s.artifactView(t.Context(), gochujang.Artifact{
		ID: "ART-0000000000000001", Name: "result.json", Kind: "experiment_output",
		Retrievable: false, ContentType: &ct, Source: &source, StepID: &step,
	})
	if v.Class != "unavailable" || v.RecordedContentType != ct || v.Source != source || v.StepID != "42" || v.StepHref != "/activity/42" {
		t.Fatalf("artifact view=%+v", v)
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

func TestInvestigationLifecycleTemplate(t *testing.T) {
	u, _ := url.Parse("http://127.0.0.1:1/v1")
	client, err := gochujang.New(gochujang.Options{BaseURL: u, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	store := cache.New(t.TempDir(), log)
	srv, err := New(config.Config{Version: "test", Commit: "abc", PublicURL: "http://localhost:8090", Addr: ":0", StartedAt: time.Now()}, client, store, log)
	if err != nil {
		t.Fatalf("template parse: %v", err)
	}
	q := gochujang.Question{ID: "Q-1111111111111111", Text: "A recorded question", Status: "open"}
	latest := &ConclusionEventView{ID: "QEV-0000000000000001", Text: "The recorded conclusion.", ToStatus: "concluded", CreatedAt: "2026-12-03T17:00:00+00:00"}
	page := InvestigationPage{
		Base:                 newBase("/investigations/Q-1111111111111111", "test", "desc", "test", "abc", "test"),
		Thread:               gochujang.Thread{Question: q},
		Question:             q,
		StatusLabel:          "open",
		Timeline:             []LifecycleEventView{{ID: "QEV-0000000000000001", EventLabel: "conclude", FromStatus: "open", ToStatus: "concluded", HasTransition: true, Note: "A recorded note.", CreatedAt: "2026-12-03T17:00:00+00:00"}},
		HasTimeline:          true,
		LatestConclusion:     latest,
		EarlierConclusions:   []ConclusionEventView{{ID: "QEV-0000000000000002", Text: "An earlier conclusion."}},
		ConclusionStatusNote: conclusionStatusNote(q, latest),
	}
	var buf bytes.Buffer
	if err := srv.templates.ExecuteTemplate(&buf, "investigation", page); err != nil {
		t.Fatalf("render investigation: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"Latest recorded conclusion", "Model-authored conclusion", "Status history", "Harness-recorded lifecycle", "Earlier recorded conclusions", "still says open"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in lifecycle render", want)
		}
	}
}

func TestTemplatesParseAndHomeRendersEmpty(t *testing.T) {
	u, _ := url.Parse("http://127.0.0.1:1/v1")
	client, err := gochujang.New(gochujang.Options{BaseURL: u, Timeout: time.Second})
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
