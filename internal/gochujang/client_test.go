package gochujang

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testClient(t *testing.T, base string) *Client {
	t.Helper()
	u, err := url.Parse(base + "/v1")
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(Options{BaseURL: u, Token: "test-token-0123456789", Timeout: 3 * time.Second, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCurrentSendsAuthAndDecodes(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"current","generated_at":"2026-12-03T16:00:00+00:00","counts":{"sessions":2}}`))
	}))
	defer srv.Close()
	c := testClient(t, srv.URL)
	cur, err := c.Current(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/current" || gotAuth != "Bearer test-token-0123456789" {
		t.Fatalf("path=%q auth=%q", gotPath, gotAuth)
	}
	if got := CountInt(cur.Counts, "sessions"); got != 2 {
		t.Fatalf("sessions=%d counts=%v", got, cur.Counts)
	}
}

// The v2 /v1/current counts object mixes integers with nested scope objects.
// Decoding must not fail on the objects, and the integer helpers must ignore
// them rather than flattening or stringifying them.
func TestCurrentDecodesNestedV2Counts(t *testing.T) {
	const body = `{
		"object": "current",
		"api_version": "v2",
		"generated_at": "2026-12-03T16:00:00+00:00",
		"counts": {
			"sessions": 2,
			"worlds": {"local": 18},
			"excluded": {"mock_sessions": 0},
			"filters": {"include_mock": false}
		}
	}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	cur, err := testClient(t, srv.URL).Current(context.Background())
	if err != nil {
		t.Fatalf("decode v2 current: %v", err)
	}
	if got := CountInt(cur.Counts, "sessions"); got != 2 {
		t.Fatalf("sessions=%d, want 2", got)
	}
	if got := CountInt(cur.Counts, "worlds"); got != 0 {
		t.Fatalf("nested worlds returned %d, want 0", got)
	}
	ints := IntegerCounts(cur.Counts)
	if len(ints) != 1 || ints["sessions"] != 2 {
		t.Fatalf("IntegerCounts=%v, want only sessions:2", ints)
	}
	// Re-encoding must preserve the nested shape for API consumers.
	encoded, err := json.Marshal(cur.Counts)
	if err != nil {
		t.Fatalf("marshal counts: %v", err)
	}
	for _, want := range []string{`"sessions":2`, `"worlds":{"local":18}`, `"filters":{"include_mock":false}`} {
		if !strings.Contains(string(encoded), want) {
			t.Fatalf("re-encoded counts missing %s: %s", want, encoded)
		}
	}
}

func TestHealth503StillDecodesBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"object":"health","status":"degraded","database":{"available":false},"generated_at":"2026-12-03T16:00:00+00:00"}`))
	}))
	defer srv.Close()
	h, err := testClient(t, srv.URL).Health(context.Background())
	var ue *UnavailableError
	if !errors.As(err, &ue) {
		t.Fatalf("want UnavailableError, got %v", err)
	}
	if h.Database.Available {
		t.Fatal("database should be unavailable")
	}
}

func TestErrorMapping(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"object":"error","error":{"code":"unauthorized","message":"bad token","status":401}}`))
	}))
	defer srv.Close()
	_, err := testClient(t, srv.URL).Current(context.Background())
	if !IsAuthError(err) {
		t.Fatalf("want auth error, got %v", err)
	}
}

func TestDoesNotFollowRedirects(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		http.Redirect(w, r, "/v1/elsewhere", http.StatusFound)
	}))
	defer srv.Close()
	_, err := testClient(t, srv.URL).Current(context.Background())
	if err == nil {
		t.Fatal("expected an error for an unfollowed redirect")
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("client followed redirect: hits=%d", hits)
	}
}

func TestObservationQueryValues(t *testing.T) {
	q := ObservationQuery{
		ListOptions: ListOptions{Limit: 5, Order: "desc"},
		World:       "synthetic",
		Trust:       "harness",
		Heldout:     boolPtr(false),
	}
	v := q.Values()
	if v.Get("world") != "synthetic" || v.Get("trust") != "harness" || v.Get("heldout") != "false" || v.Get("limit") != "5" {
		t.Fatalf("unexpected values: %v", v)
	}
}

func TestSourceQueryValues(t *testing.T) {
	q := SourceQuery{IncludeMock: true, IncludeSynthetic: true, Limit: 10}
	v := q.Values()
	if v.Get("include_mock") != "true" || v.Get("include_synthetic") != "true" || v.Get("limit") != "10" {
		t.Fatalf("unexpected source values: %v", v)
	}
	if q.Raw {
		t.Fatal("raw should default off")
	}
	o := ObservationQuery{IncludeMock: boolPtr(true), IncludeSynthetic: boolPtr(true), Domain: "example.org", Provenance: "http"}
	v = o.Values()
	if v.Get("include_mock") != "true" || v.Get("include_synthetic") != "true" || v.Get("domain") != "example.org" || v.Get("provenance") != "http" {
		t.Fatalf("unexpected observation values: %v", v)
	}
}

func TestValidID(t *testing.T) {
	if !ValidID("Q-34b113faab99b166") || !ValidID("OBS-b7bbfb9050afcc51") {
		t.Fatal("valid ids rejected")
	}
	for _, id := range []string{"", "Q-123", "Q-../../etc", "Q-34B113FAAB99B166", "S-8d98db3edf1ba5ba/raw"} {
		if ValidID(id) {
			t.Errorf("invalid id accepted: %q", id)
		}
	}
}

func TestOfflineClassification(t *testing.T) {
	u, _ := url.Parse("http://127.0.0.1:1/v1")
	c, _ := New(Options{BaseURL: u, Timeout: 200 * time.Millisecond})
	_, err := c.Current(context.Background())
	if err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("want offline error, got %v", err)
	}
}

func boolPtr(v bool) *bool { return &v }
