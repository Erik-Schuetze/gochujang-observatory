package web

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/config"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

const v2CurrentFixture = `{
  "object": "current",
  "api_version": "v2",
  "generated_at": "2026-12-03T16:00:00+00:00",
  "mode": "live",
  "session": {"id": "S-8d98db3edf1ba5ba", "status": "running", "provenance": "real"},
  "open_questions": [],
  "unresolved_predictions": [],
  "recent_activity": [],
  "evidence_balance": {"harness": 35, "local": 4},
  "counts": {
    "sessions": 2,
    "worlds": {"local": 18},
    "excluded": {"mock_sessions": 0},
    "filters": {"include_mock": false}
  }
}`

// TestAPILiveValidV2CurrentStaysLive is the regression guard for the audit:
// a valid v2 /v1/current body with nested counts objects must decode, stay
// live, and report upstream_ok instead of falling back to a stale cache with
// a public "API unreachable" banner.
func TestAPILiveValidV2CurrentStaysLive(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/current":
			_, _ = io.WriteString(w, v2CurrentFixture)
		case "/v1/health":
			_, _ = io.WriteString(w, `{"object":"health","status":"ok","database":{"available":true}}`)
		default:
			// /v1/sync is optional in live mode.
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	u, err := url.Parse(upstream.URL + "/v1")
	if err != nil {
		t.Fatal(err)
	}
	client, err := gochujang.New(gochujang.Options{BaseURL: u, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	store := cache.New(t.TempDir(), log)
	srv, err := New(config.Config{Version: "test", Commit: "abc", PublicURL: "http://localhost:8090", Addr: ":0", StartedAt: time.Now()}, client, store, log)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/live", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Source     string         `json:"source"`
		UpstreamOK bool           `json:"upstream_ok"`
		CheckedAt  string         `json:"checked_at"`
		Counts     map[string]any `json:"counts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode /api/live: %v body=%s", err, rec.Body.String())
	}
	if !body.UpstreamOK {
		t.Fatalf("upstream_ok=false; body=%s", rec.Body.String())
	}
	if body.Source != "live" {
		t.Fatalf("source=%q, want live", body.Source)
	}
	if body.CheckedAt == "" {
		t.Fatal("checked_at is empty")
	}
	if got, ok := body.Counts["sessions"].(float64); !ok || got != 2 {
		t.Fatalf("counts.sessions=%v, want 2", body.Counts["sessions"])
	}
	worlds, ok := body.Counts["worlds"].(map[string]any)
	if !ok || worlds["local"] != float64(18) {
		t.Fatalf("counts.worlds was not preserved: %v", body.Counts["worlds"])
	}
}

func TestStaticPathHasNoRedirectLoop(t *testing.T) {
	srv := newTestServer(t)
	for _, path := range []string{"/static/", "/static/base.css"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code >= 300 && rec.Code < 400 {
			t.Fatalf("%s redirected to %q (code %d)", path, rec.Header().Get("Location"), rec.Code)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status=%d", path, rec.Code)
		}
	}
	// Exact /static answers directly instead of bouncing through /static/.
	req := httptest.NewRequest(http.MethodGet, "/static", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code >= 300 && rec.Code < 400 {
		t.Fatalf("/static redirected to %q", rec.Header().Get("Location"))
	}
}

func TestRequestIDSanitized(t *testing.T) {
	srv := newTestServer(t)
	cases := []struct {
		in   string
		keep bool
	}{
		{"abc", false},
		{"<script>alert(1)</script>", false},
		{"has spaces in it", false},
		{strings.Repeat("a", 65), false},
		{"short-1", false},
		{"valid-_ID123", true},
		{strings.Repeat("a", 64), true},
		{strings.Repeat("a", 8), true},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req.Header.Set("X-Request-Id", tc.in)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		got := rec.Header().Get("X-Request-Id")
		if tc.keep {
			if got != tc.in {
				t.Errorf("request id %q was rewritten to %q", tc.in, got)
			}
			continue
		}
		if got == tc.in {
			t.Errorf("unsafe request id %q was echoed", tc.in)
		}
		if !requestIDPattern.MatchString(got) {
			t.Errorf("generated request id %q is not valid", got)
		}
	}
}

func TestCacheDirLabelHidesContainerPath(t *testing.T) {
	if got := cacheDirLabel("/var/cache/gochujang"); got != "gochujang" {
		t.Fatalf("cacheDirLabel=%q", got)
	}
	if got := cacheDirLabel(""); got != "memory only" {
		t.Fatalf("cacheDirLabel(empty)=%q", got)
	}
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	u, _ := url.Parse("http://127.0.0.1:1/v1")
	client, err := gochujang.New(gochujang.Options{BaseURL: u, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	store := cache.New(t.TempDir(), log)
	srv, err := New(config.Config{Version: "test", Commit: "abc", PublicURL: "http://localhost:8090", Addr: ":0", StartedAt: time.Now()}, client, store, log)
	if err != nil {
		t.Fatal(err)
	}
	return srv
}
