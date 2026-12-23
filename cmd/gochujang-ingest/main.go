// Command gochujang-ingest is the cluster-side receiver for Gochujang research
// generations. It authenticates uploads, validates a complete generation and
// atomically promotes it to the active generation on a durable volume. The
// replica API reads the resulting current.json read-only.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/ingest"
)

var (
	version = "dev"
	commit  = "unknown"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gochujang-ingest:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := ingest.LoadConfig()
	if err != nil {
		return err
	}
	log := newLogger(cfg.LogLevel)
	slog.SetDefault(log)

	store, err := ingest.OpenStore(ingest.Options{
		Root:             cfg.Root,
		Retention:        cfg.Retention,
		StagingTTL:       cfg.StagingTTL,
		ArtifactBytes:    cfg.ArtifactBytes,
		GenerationBytes:  cfg.GenerationBytes,
		MaxManifestBytes: cfg.MaxManifestBytes,
		Log:              log,
	})
	if err != nil {
		return err
	}
	store.GC()

	stopGC := make(chan struct{})
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				store.GC()
			case <-stopGC:
				return
			}
		}
	}()

	srv := ingest.NewServer(cfg, store, log, version, commit)
	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       10 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("gochujang-ingest listening", "addr", cfg.Addr, "root", cfg.Root,
			"version", version, "commit", commit)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		close(stopGC)
		return err
	case sig := <-sigCh:
		log.Info("shutting down", "signal", sig.String())
	}
	close(stopGC)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return httpServer.Shutdown(ctx)
}

func newLogger(level string) *slog.Logger {
	var lvl slog.Level
	switch strings.ToLower(level) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn", "warning":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))
}
