package web

import (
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

func newArtifactServer(t *testing.T, contentType string, body []byte,
	contentLength string) *Server {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/content") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
			return
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		if contentLength != "" {
			w.Header().Set("Content-Length", contentLength)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}))
	t.Cleanup(upstream.Close)
	base, err := url.Parse(upstream.URL + "/v1")
	if err != nil {
		t.Fatal(err)
	}
	client, err := gochujang.New(gochujang.Options{
		BaseURL: base, Token: "test-token-0123456789", Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	server, err := New(config.Config{
		BaseURL: base, APIToken: "test-token-0123456789",
		Timeout: 5 * time.Second, PublicURL: "http://localhost:8090",
		StartedAt: time.Now().UTC(),
	}, client, cache.New("", log), log)
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func artifactRequest(server *Server, path string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.RemoteAddr = "127.0.0.1:1234"
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	return recorder
}

const testArtifactID = "ART-0123456789abcdef"

func TestArtifactContentNeverExecutesGeneratedMarkup(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		body        string
		inline      bool
	}{
		{"html", "text/html; charset=utf-8", "<script>alert(1)</script>", false},
		{"xhtml", "application/xhtml+xml", "<html><script>x</script></html>", false},
		{"svg", "image/svg+xml", `<svg xmlns="http://www.w3.org/2000/svg"><script>x</script></svg>`, false},
		{"javascript", "application/javascript", "alert(1)", false},
		{"wasm", "application/wasm", "\x00asm", false},
		{"plain", "text/plain; charset=utf-8", "just text", true},
		{"markdown", "text/markdown; charset=utf-8", "# heading", true},
		{"png", "image/png", "\x89PNG\r\n\x1a\nbody", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := newArtifactServer(t, tc.contentType, []byte(tc.body), "")
			recorder := artifactRequest(
				server, "/laboratory/artifacts/"+testArtifactID+"/content")
			if recorder.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			disposition := recorder.Header().Get("Content-Disposition")
			if tc.inline {
				if !strings.HasPrefix(disposition, "inline") {
					t.Fatalf("content-disposition=%q", disposition)
				}
				if got := recorder.Header().Get("Content-Type"); got != tc.contentType {
					t.Fatalf("content-type=%q", got)
				}
			} else {
				if !strings.HasPrefix(disposition, "attachment") {
					t.Fatalf("content-disposition=%q", disposition)
				}
				if got := recorder.Header().Get("Content-Type"); got != "application/octet-stream" {
					t.Fatalf("content-type=%q want octet-stream", got)
				}
			}
			if got := recorder.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Fatalf("nosniff=%q", got)
			}
			if got := recorder.Header().Get("Content-Security-Policy"); !strings.Contains(got, "sandbox") ||
				!strings.HasPrefix(got, "default-src 'none'") {
				t.Fatalf("csp=%q", got)
			}
			if got := recorder.Header().Get("Cross-Origin-Resource-Policy"); got != "same-origin" {
				t.Fatalf("corp=%q", got)
			}
		})
	}
}

func TestArtifactContentRejectsOversizedStreamBeforeCopying(t *testing.T) {
	server := newArtifactServer(t, "text/plain", []byte("small"),
		"104857600")
	recorder := artifactRequest(
		server, "/laboratory/artifacts/"+testArtifactID+"/content")
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestArtifactContentRejectsInvalidID(t *testing.T) {
	server := newArtifactServer(t, "text/plain", []byte("small"), "")
	recorder := artifactRequest(
		server, "/laboratory/artifacts/../../etc/passwd/content")
	if recorder.Code == http.StatusOK {
		t.Fatalf("path traversal served content: %q", recorder.Body.String())
	}
	if recorder.Code != http.StatusNotFound && recorder.Code != http.StatusMovedPermanently &&
		recorder.Code != http.StatusPermanentRedirect &&
		recorder.Code != http.StatusTemporaryRedirect {
		t.Fatalf("status=%d", recorder.Code)
	}
}
