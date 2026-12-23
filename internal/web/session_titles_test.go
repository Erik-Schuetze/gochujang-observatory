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

func testServer(t *testing.T) *Server {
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
		t.Fatalf("server: %v", err)
	}
	return srv
}

func TestSessionDisplayTitle(t *testing.T) {
	mode := "free"
	id := "S-1111111111111111"
	curated := gochujang.Session{
		ID: id, Mode: &mode, Status: "finished", Provenance: "real",
		Config: json.RawMessage(`{"mode":"free","curated_title":"Coin run off-by-one audit"}`),
	}
	if got := sessionDisplayTitle(curated, nil); got != "Coin run off-by-one audit" {
		t.Fatalf("curated title=%q", got)
	}

	episodes := []gochujang.Episode{
		{Title: "Free session: no tool call", CreatedAt: "2026-12-23T18:28:02+00:00", Tags: []string{"harness-generated", "free-session"}},
		{Title: "Checked the coin-run CDF", CreatedAt: "2026-12-23T18:20:00+00:00", Tags: []string{"open"}},
	}
	plain := gochujang.Session{ID: id, Mode: &mode, Status: "finished"}
	if got := sessionDisplayTitle(plain, episodes); got != "Checked the coin-run CDF" {
		t.Fatalf("episode title fallback=%q", got)
	}
	if got := sessionDisplayTitle(plain, nil); got != "Free session finished" {
		t.Fatalf("status fallback=%q", got)
	}

	running := gochujang.Session{ID: id, Mode: &mode, Status: "running"}
	if got := sessionDisplayTitle(running, nil); got != "Free session in progress" {
		t.Fatalf("running fallback=%q", got)
	}
	interrupted := gochujang.Session{ID: id, Mode: &mode, Status: "interrupted"}
	if got := sessionDisplayTitle(interrupted, nil); got != "Interrupted free session" {
		t.Fatalf("interrupted fallback=%q", got)
	}
	if got := sessionDisplayTitle(gochujang.Session{ID: id}, nil); got != "Session" {
		t.Fatalf("bare fallback=%q", got)
	}
	if got := curatedSessionTitle(gochujang.Session{Config: json.RawMessage(`{bad`)}); got != "" {
		t.Fatalf("malformed config title=%q", got)
	}
}

func TestHomeIntroIsPresentWithoutEmDash(t *testing.T) {
	srv := testServer(t)
	base := newBase("/", "test", "desc", "test", "abc", "test")
	var buf bytes.Buffer
	if err := srv.templates.ExecuteTemplate(&buf, "home", HomePage{Base: base}); err != nil {
		t.Fatalf("render home: %v", err)
	}
	out := buf.String()
	start := strings.Index(out, `<div class="home-intro">`)
	if start < 0 {
		t.Fatalf("home intro div missing: %s", out[:400])
	}
	end := strings.Index(out[start:], "</div>")
	if end < 0 {
		t.Fatal("home intro div is not closed")
	}
	intro := out[start : start+end]
	if !strings.Contains(intro, "Gochu is a freerange AI Agent that got its own sandbox to be free and explore. This observatory gives you insights in what it is doing with its time.") {
		t.Fatalf("home intro copy missing: %s", intro)
	}
	if strings.Contains(intro, "—") || strings.Contains(intro, "–") {
		t.Fatalf("home intro must not contain an em or en dash: %s", intro)
	}
}

func TestSessionTemplateUsesHumanHeading(t *testing.T) {
	srv := testServer(t)
	mode := "free"
	session := gochujang.Session{
		ID: "S-1111111111111111", Mode: &mode, Status: "running",
		Provenance: "real", StartedAt: "2026-12-23T18:00:00+00:00",
		Config: json.RawMessage(`{"mode":"free"}`),
	}
	page := SessionPage{
		Base:    newBase("/sessions/S-1111111111111111", "test", "desc", "test", "abc", "test"),
		Heading: "Coin run off-by-one audit",
		Session: session,
	}
	var buf bytes.Buffer
	if err := srv.templates.ExecuteTemplate(&buf, "session", page); err != nil {
		t.Fatalf("render session: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, `<h1>Coin run off-by-one audit</h1>`) {
		t.Fatalf("session heading not rendered: %s", out[:500])
	}
	if strings.Contains(out, `<h1>Session S-`) {
		t.Fatal("session page still uses raw S-id as h1")
	}
	if !strings.Contains(out, `Session S-1111…1111`) {
		t.Fatalf("short session id missing from eyebrow: %s", out[:500])
	}
}

func TestImageArtifactClassificationAndTemplate(t *testing.T) {
	image := gochujang.Artifact{
		ID: "ART-0123456789abcdef", Name: "plot.png", Kind: "file",
		Retrievable: true,
		File: gochujang.ArtifactFile{
			ContentType: "image/png", Inline: true, Retrievable: true,
		},
	}
	class, _ := artifactClass(image, "image/png")
	if class != "image" {
		t.Fatalf("png class=%q", class)
	}
	fallback := image
	fallback.File.ContentType = "application/octet-stream"
	if class, _ := artifactClass(fallback, "application/octet-stream"); class != "image" {
		t.Fatalf("png extension fallback class=%q", class)
	}
	srv := testServer(t)
	view := srv.artifactView(t.Context(), image)
	if view.Class != "image" || view.Summary != "Image preview" {
		t.Fatalf("artifact view=%+v", view)
	}
	page := ArtifactPage{
		Base: newBase("/laboratory/artifacts/"+image.ID, "plot.png", "desc", "test", "abc", "test"),
		View: view,
	}
	var buf bytes.Buffer
	if err := srv.templates.ExecuteTemplate(&buf, "artifact", page); err != nil {
		t.Fatalf("render artifact: %v", err)
	}
	out := buf.String()
	want := `<img src="/laboratory/artifacts/ART-0123456789abcdef/content" alt="plot.png"`
	if !strings.Contains(out, want) {
		t.Fatalf("image artifact did not render <img>: %s", out[:800])
	}
}
