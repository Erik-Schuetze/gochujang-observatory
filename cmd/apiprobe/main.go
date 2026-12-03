// Command apiprobe records a small, GET-only contract snapshot from the Gochu
// API for replay tests. It never reads Gochu's database, workspace or files.
// It is a development tool and is not part of the observatory image.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/config"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochu"
)

func main() {
	out := flag.String("out", "testdata/contract", "output directory")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fatal(err)
	}
	client, err := gochu.New(gochu.Options{BaseURL: cfg.BaseURL, Token: cfg.APIToken, Timeout: cfg.Timeout, Version: "apiprobe"})
	if err != nil {
		fatal(err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	calls := []struct {
		name string
		fn   func(context.Context) (any, error)
	}{
		{"health", func(ctx context.Context) (any, error) { return client.Health(ctx) }},
		{"capabilities", func(ctx context.Context) (any, error) { return client.Capabilities(ctx) }},
		{"status", func(ctx context.Context) (any, error) { return client.Status(ctx) }},
		{"current", func(ctx context.Context) (any, error) { return client.Current(ctx) }},
		{"metrics", func(ctx context.Context) (any, error) { return client.Metrics(ctx) }},
		{"sessions", func(ctx context.Context) (any, error) {
			return client.Sessions(ctx, gochu.SessionQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		}},
		{"activity", func(ctx context.Context) (any, error) {
			return client.Activity(ctx, gochu.ActivityQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		}},
		{"observations", func(ctx context.Context) (any, error) {
			return client.Observations(ctx, gochu.ObservationQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		}},
		{"questions", func(ctx context.Context) (any, error) {
			return client.Questions(ctx, gochu.QuestionQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		}},
		{"threads", func(ctx context.Context) (any, error) {
			return client.Threads(ctx, gochu.ListOptions{Limit: 500})
		}},
		{"episodes", func(ctx context.Context) (any, error) {
			return client.Episodes(ctx, gochu.EpisodeQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		}},
		{"notes", func(ctx context.Context) (any, error) {
			return client.Notes(ctx, gochu.NoteQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		}},
		{"theories", func(ctx context.Context) (any, error) {
			return client.Theories(ctx, gochu.TheoryQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		}},
		{"predictions", func(ctx context.Context) (any, error) {
			return client.Predictions(ctx, gochu.PredictionQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		}},
		{"revisions", func(ctx context.Context) (any, error) {
			return client.Revisions(ctx, gochu.RevisionQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		}},
		{"surprises", func(ctx context.Context) (any, error) {
			return client.Surprises(ctx, gochu.SurpriseQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		}},
		{"experiments", func(ctx context.Context) (any, error) {
			return client.Experiments(ctx, gochu.ExperimentQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		}},
		{"experiment-runs", func(ctx context.Context) (any, error) {
			return client.ExperimentRuns(ctx, gochu.RunQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		}},
		{"artifacts", func(ctx context.Context) (any, error) {
			return client.Artifacts(ctx, gochu.ArtifactQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		}},
		{"memory", func(ctx context.Context) (any, error) { return client.Memory(ctx) }},
		{"skills", func(ctx context.Context) (any, error) { return client.Skills(ctx) }},
		{"self-model", func(ctx context.Context) (any, error) { return client.SelfModel(ctx) }},
	}

	for _, call := range calls {
		v, err := call.fn(ctx)
		if err != nil {
			fatal(fmt.Errorf("%s: %w", call.name, err))
		}
		body, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			fatal(fmt.Errorf("%s: marshal: %w", call.name, err))
		}
		if err := os.WriteFile(filepath.Join(*out, call.name+".json"), append(body, '\n'), 0o644); err != nil {
			fatal(err)
		}
		fmt.Println(call.name)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "apiprobe:", err)
	os.Exit(1)
}
