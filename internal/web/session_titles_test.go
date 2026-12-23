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
	if got := sessionDisplayTitle(running, nil); got != "Free session at last sync" {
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
	if !strings.Contains(intro, "Gochu is a local AI agent with a sandbox and no assigned task in free mode. It runs when the host computer is available. This archive shows what the harness recorded, including sessions that ended without a tool call.") {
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
		Base: newBase("/artifacts/"+image.ID, "plot.png", "desc", "test", "abc", "test"),
		View: view,
	}
	var buf bytes.Buffer
	if err := srv.templates.ExecuteTemplate(&buf, "artifact", page); err != nil {
		t.Fatalf("render artifact: %v", err)
	}
	out := buf.String()
	want := `<img src="/artifacts/ART-0123456789abcdef/content" alt="plot.png"`
	if !strings.Contains(out, want) {
		t.Fatalf("image artifact did not render <img>: %s", out[:800])
	}
}

func TestFreeSessionEvidence(t *testing.T) {
	srv := testServer(t)
	mode := "free"
	s := gochujang.Session{
		ID: "S-1111111111111111", Mode: &mode, Status: "token_budget",
		Config: json.RawMessage(`{"context":{"framing":"minimal","window_index":2},
			"free_record":{"version":1,"end":"truncated","model_calls":6,
			"completion_tokens":4200,"model_seconds":92.4,"actions":{"fs_list":3,"fs_read":1}}}`),
	}
	if sessionState(s) != "generation cut short" {
		t.Fatal("lost the backend length limit")
	}
	var buf bytes.Buffer
	page := SessionPage{
		Base:    newBase("/sessions/"+s.ID, "test", "desc", "test", "abc", "test"),
		Session: s,
		Heading: "Workspace",
	}
	if err := srv.templates.ExecuteTemplate(&buf, "session", page); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"length limit", "3 directory listings", "1 file read", "92.4 s", "Session in this run"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("missing %q", want)
		}
	}
	s.Config = json.RawMessage(`{"free_record":{"version":2}}`)
	s.Status = "thinking"
	stamp := "2026-12-23T12:00:00Z"
	s.EndedAt = &stamp
	if freeSession(s) != nil || sessionState(s) != "ended · final status unconfirmed" {
		t.Fatal("unsupported or inconsistent record attributed a live state")
	}
}

func TestFreeStudySession(t *testing.T) {
	srv := testServer(t)
	mode := "free"
	s := gochujang.Session{
		ID: "S-2222222222222222", Mode: &mode, Status: "finished",
		Config: json.RawMessage(`{"free_record":{"version":1,"end":"finish",
			"actions":{"board_post":1,"job_start":1},
			"habitat":{"kind":"shelf","initial_files":5},
			"history":{"complete":true,"starting":5,"encountered":1,
				"links":[{"previous":"S-1111111111111111","read":5}]},
			"background":{"mode":"delayed","delay_s":30,"started":1},
			"board":{"social":"shared","seat":"B","pair_turn":2,"posts":1,
				"other_entries":1,"sources":["S-1111111111111111"]}}}`),
	}
	step := gochujang.Step{
		ID: 77, N: 7, Phase: "action", Kind: "board_post", Status: "completed",
		Detail: json.RawMessage(`{"tool_failed":false,"args":"{\"text\":\"<b>hello</b>\"}"}`),
	}
	page := SessionPage{
		Base:     newBase("/sessions/"+s.ID, "test", "desc", "test", "abc", "test"),
		Session:  s,
		Heading:  "Session",
		Activity: []gochujang.Step{step},
	}
	var buf bytes.Buffer
	if err := srv.templates.ExecuteTemplate(&buf, "session", page); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"shelf", "read at step 5", "Simulated wait", "History B",
		"/sessions/S-1111111111111111", "1 post attempt", "&lt;b&gt;hello&lt;/b&gt;"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("missing %q", want)
		}
	}
	step.Detail = json.RawMessage(`{"tool_failed":true,"args":"{\"text\":\"hidden\"}"}`)
	if boardPost(step) != "" {
		t.Fatal("showed a failed post")
	}
}

func TestFreeClosingUsesOnlyTheTerminalStep(t *testing.T) {
	mode := "free"
	s := gochujang.Session{
		ID: "S-3333333333333333", Mode: &mode, Status: "finished", LastStep: 13,
		Config: json.RawMessage(`{"context":{"framing":"minimal","opening":"unattended"},
			"free_record":{"version":1,"end":"finish","actions":{"finish":1}}}`),
	}
	step := gochujang.Step{
		ID: 121, SessionID: s.ID, N: 13, Phase: "action", Kind: "finish", Status: "completed",
		Detail: json.RawMessage(`{"tool_failed":false,"args":"{\"reason\":\"Awaiting <input>.\"}"}`),
	}
	c := closingFromStep(s, "finish", step)
	if c == nil || c.Text != "Awaiting <input>." || c.StepID != 121 {
		t.Fatal("lost model-supplied finish reason")
	}
	page := SessionPage{
		Base:    newBase("/sessions/"+s.ID, "test", "desc", "test", "abc", "test"),
		Session: s,
		Heading: "Survey",
		Closing: c,
	}
	var buf bytes.Buffer
	if err := testServer(t).templates.ExecuteTemplate(&buf, "session", page); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Awaiting &lt;input&gt;.", "session ended", "/activity/121", "unattended"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("missing %q", want)
		}
	}
	step.Phase, step.Kind = "model", "chat"
	step.Detail = json.RawMessage(`{"response_kind":"text_stop","content":"Done.","reasoning_excerpt":"private"}`)
	if note := closingFromStep(s, "text_stop", step); note == nil || note.Text != "Done." {
		t.Fatal("expected only the final visible reply")
	}
	step.N--
	if closingFromStep(s, "text_stop", step) != nil {
		t.Fatal("used an earlier step")
	}
	step.N++
	step.SessionID = "S-4444444444444444"
	if closingFromStep(s, "text_stop", step) != nil {
		t.Fatal("used another session's text")
	}
}
