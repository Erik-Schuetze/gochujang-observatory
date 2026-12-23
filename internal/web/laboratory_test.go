package web

import (
	"bytes"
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

func laboratorySID(v string) *string { return &v }

func workshopSessions() map[string]gochujang.Session {
	return map[string]gochujang.Session{
		"S-real":  {ID: "S-real", Provenance: "real"},
		"S-mock":  {ID: "S-mock", Provenance: "mock"},
		"S-cal":   {ID: "S-cal", Provenance: "calibration"},
		"S-unk":   {ID: "S-unk", Provenance: "unknown"},
		"S-empty": {ID: "S-empty"},
	}
}

func TestWorkshopResearchScopeFiltersArchivalRecords(t *testing.T) {
	sessions := workshopSessions()
	experiments := []gochujang.Experiment{
		{ID: "EXP-real", SessionID: laboratorySID("S-real")},
		{ID: "EXP-mock", SessionID: laboratorySID("S-mock")},
		{ID: "EXP-cal", SessionID: laboratorySID("S-cal")},
		{ID: "EXP-unknown", SessionID: laboratorySID("S-unk")},
		{ID: "EXP-empty", SessionID: laboratorySID("S-empty")},
		{ID: "EXP-nil"},
		{ID: "EXP-missing", SessionID: laboratorySID("S-not-loaded")},
	}
	gotExperiments := filterWorkshopExperiments(experiments, sessions)
	assertWorkshopIDs(t, "experiments", experimentIDs(gotExperiments),
		"EXP-real", "EXP-unknown", "EXP-empty", "EXP-nil", "EXP-missing")

	artifacts := []gochujang.Artifact{
		{ID: "ART-real", SessionID: laboratorySID("S-real")},
		{ID: "ART-mock", SessionID: laboratorySID("S-mock")},
		{ID: "ART-cal", SessionID: laboratorySID("S-cal")},
		{ID: "ART-nil"},
	}
	gotArtifacts := filterWorkshopArtifacts(artifacts, sessions)
	if len(gotArtifacts) != 2 || gotArtifacts[0].ID != "ART-real" || gotArtifacts[1].ID != "ART-nil" {
		t.Fatalf("artifacts=%v", artifactIDs(gotArtifacts))
	}

	predictions := []gochujang.Prediction{
		{ID: "P-real", SessionID: laboratorySID("S-real")},
		{ID: "P-mock", SessionID: laboratorySID("S-mock")},
		{ID: "P-cal", SessionID: laboratorySID("S-cal")},
		{ID: "P-nil"},
	}
	gotPredictions := filterWorkshopPredictions(predictions, sessions)
	if len(gotPredictions) != 2 || gotPredictions[0].ID != "P-real" || gotPredictions[1].ID != "P-nil" {
		t.Fatalf("predictions=%v", predictionIDs(gotPredictions))
	}

	steps := []gochujang.Step{
		{ID: 1, SessionID: "S-real"},
		{ID: 2, SessionID: "S-mock"},
		{ID: 3, SessionID: "S-cal"},
		{ID: 4, SessionID: "S-unk"},
	}
	gotSteps := filterWorkshopSteps(steps, sessions)
	if len(gotSteps) != 2 || gotSteps[0].ID != 1 || gotSteps[1].ID != 4 {
		t.Fatalf("steps=%v", stepIDs(gotSteps))
	}
}

func TestWorkshopResearchScopeFiltersRunsByExperimentAndSession(t *testing.T) {
	sessions := workshopSessions()
	experiments := []gochujang.Experiment{
		{ID: "EXP-real", SessionID: laboratorySID("S-real")},
		{ID: "EXP-mock", SessionID: laboratorySID("S-mock")},
		{ID: "EXP-cal", SessionID: laboratorySID("S-cal")},
	}
	runs := []gochujang.ExperimentRun{
		{ID: "RUN-real", ExperimentID: "EXP-real"},
		{ID: "RUN-mock-exp", ExperimentID: "EXP-mock"},
		{ID: "RUN-cal-exp", ExperimentID: "EXP-cal"},
		{ID: "RUN-own-mock", ExperimentID: "EXP-real", SessionID: laboratorySID("S-mock")},
		{ID: "RUN-unknown-exp", ExperimentID: "EXP-not-loaded"},
		{ID: "RUN-unknown-session", ExperimentID: "EXP-not-loaded", SessionID: laboratorySID("S-not-loaded")},
	}
	got := filterWorkshopRuns(runs, experiments, sessions)
	want := []string{"RUN-real", "RUN-unknown-exp", "RUN-unknown-session"}
	if ids := runIDs(got); !equalStrings(ids, want) {
		t.Fatalf("runs=%v want=%v", ids, want)
	}
}

func TestLaboratoryTemplateEmptyStatePointsToArchive(t *testing.T) {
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
	base := newBase("/laboratory", "test", "desc", "test", "abc", "test")
	var buf bytes.Buffer
	if err := srv.templates.ExecuteTemplate(&buf, "laboratory", LaboratoryPage{Base: base, Empty: true}); err != nil {
		t.Fatalf("render laboratory: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"No research-scope workshop records have been recorded.",
		"/archive#archived-workshop-records",
		"do not enter the workshop index",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in empty workshop render", want)
		}
	}
	for _, unexpected := range []string{"Frozen experiments</h2>", "Experiment runs</h2>", "Artifacts</h2>"} {
		if strings.Contains(out, unexpected) {
			t.Fatalf("empty workshop rendered %q", unexpected)
		}
	}
}

func TestLaboratoryTemplateResearchRecordStillRenders(t *testing.T) {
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
	exp := gochujang.Experiment{ID: "EXP-real", Title: "Real research experiment", Mode: "exploratory", Status: "completed", CreatedAt: "2026-12-03T20:00:00+00:00"}
	page := LaboratoryPage{
		Base:        newBase("/laboratory", "test", "desc", "test", "abc", "test"),
		Experiments: []ExperimentView{newExperimentView(exp, nil)},
		HasArchived: true,
	}
	var buf bytes.Buffer
	if err := srv.templates.ExecuteTemplate(&buf, "laboratory", page); err != nil {
		t.Fatalf("render laboratory: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "Real research experiment") {
		t.Fatal("research-scope experiment was not rendered")
	}
	if !strings.Contains(out, "/archive#archived-workshop-records") {
		t.Fatal("workshop did not point to archived records")
	}
	if strings.Contains(out, "No research-scope workshop records") {
		t.Fatal("non-empty workshop rendered the empty state")
	}
}

func experimentIDs(items []gochujang.Experiment) []string {
	out := make([]string, len(items))
	for i, v := range items {
		out[i] = v.ID
	}
	return out
}

func artifactIDs(items []gochujang.Artifact) []string {
	out := make([]string, len(items))
	for i, v := range items {
		out[i] = v.ID
	}
	return out
}

func predictionIDs(items []gochujang.Prediction) []string {
	out := make([]string, len(items))
	for i, v := range items {
		out[i] = v.ID
	}
	return out
}

func stepIDs(items []gochujang.Step) []int64 {
	out := make([]int64, len(items))
	for i, v := range items {
		out[i] = v.ID
	}
	return out
}

func runIDs(items []gochujang.ExperimentRun) []string {
	out := make([]string, len(items))
	for i, v := range items {
		out[i] = v.ID
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func assertWorkshopIDs(t *testing.T, label string, got []string, want ...string) {
	t.Helper()
	if !equalStrings(got, want) {
		t.Fatalf("%s=%v want=%v", label, got, want)
	}
}
