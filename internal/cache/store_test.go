package cache

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

type sample struct {
	Value string `json:"value"`
}

func testStore(t *testing.T) *Store {
	t.Helper()
	return New(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestFetchLiveThenFresh(t *testing.T) {
	s := testStore(t)
	calls := 0
	fn := func(context.Context) (sample, string, error) {
		calls++
		return sample{Value: "ok"}, "2026-12-03T16:00:00+00:00", nil
	}
	v, meta, err := Fetch(context.Background(), s, "k", Spec{TTL: time.Hour, MaxStale: time.Hour}, fn)
	if err != nil || v.Value != "ok" || meta.Source != "live" {
		t.Fatalf("v=%v meta=%+v err=%v", v, meta, err)
	}
	v, meta, err = Fetch(context.Background(), s, "k", Spec{TTL: time.Hour, MaxStale: time.Hour}, fn)
	if err != nil || v.Value != "ok" || meta.Source != "fresh" || calls != 1 {
		t.Fatalf("v=%v meta=%+v calls=%d err=%v", v, meta, calls, err)
	}
}

func TestFetchFallsBackToCache(t *testing.T) {
	s := testStore(t)
	fn := func(context.Context) (sample, string, error) { return sample{Value: "cached"}, "t", nil }
	if _, _, err := Fetch(context.Background(), s, "k", Spec{TTL: 0, MaxStale: time.Hour}, fn); err != nil {
		t.Fatal(err)
	}
	fail := func(context.Context) (sample, string, error) { return sample{}, "", errors.New("offline") }
	v, meta, err := Fetch(context.Background(), s, "k", Spec{TTL: 0, MaxStale: time.Hour}, fail)
	if err != nil {
		t.Fatalf("cached fallback returned error: %v", err)
	}
	if v.Value != "cached" || meta.Source != "cached" || meta.Err == nil {
		t.Fatalf("v=%v meta=%+v", v, meta)
	}
}

func TestFetchNoCacheReturnsError(t *testing.T) {
	s := testStore(t)
	fail := func(context.Context) (sample, string, error) { return sample{}, "", errors.New("offline") }
	if _, _, err := Fetch(context.Background(), s, "missing", Spec{TTL: 0, MaxStale: time.Hour}, fail); err == nil {
		t.Fatal("expected error without a cached snapshot")
	}
}

func TestStats(t *testing.T) {
	s := testStore(t)
	fn := func(context.Context) (sample, string, error) { return sample{Value: "ok"}, "t", nil }
	if _, _, err := Fetch(context.Background(), s, "k", Spec{}, fn); err != nil {
		t.Fatal(err)
	}
	st := s.Stats()
	if st.Entries < 1 || st.Bytes <= 0 {
		t.Fatalf("stats=%+v", st)
	}
}
