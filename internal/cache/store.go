// Package cache keeps the last successful normalized response for each API
// query. It is a convenience cache, never a source of truth: values are always
// labeled with when they were fetched, and stale data is never presented as
// current activity.
package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

type Spec struct {
	// TTL controls how long a cached value may be used without contacting the
	// API. A zero TTL always attempts a fresh request.
	TTL time.Duration
	// MaxStale is the longest an error may be masked with cached data.
	MaxStale time.Duration
}

type Entry struct {
	Key         string          `json:"key"`
	FetchedAt   time.Time       `json:"fetched_at"`
	GeneratedAt string          `json:"generated_at"`
	Value       json.RawMessage `json:"value"`
}

type Meta struct {
	Source      string // live, fresh, cached
	FetchedAt   time.Time
	GeneratedAt string
	Err         error
}

func (m Meta) Age() time.Duration {
	if m.FetchedAt.IsZero() {
		return 0
	}
	return time.Since(m.FetchedAt)
}

type Stats struct {
	Entries int
	Bytes   int64
	Dir     string
}

type Store struct {
	dir    string
	log    *slog.Logger
	group  singleflight.Group
	mu     sync.RWMutex
	mem    map[string]*Entry
	maxMem int
}

func New(dir string, log *slog.Logger) *Store {
	s := &Store{dir: dir, log: log, mem: make(map[string]*Entry), maxMem: 256}
	if dir == "" {
		return s
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Warn("cache directory unavailable; continuing with memory cache", "dir", dir, "err", err)
		s.dir = ""
	}
	return s
}

func (s *Store) Dir() string { return s.dir }

func keyName(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:]) + ".json"
}

func (s *Store) get(key string) (*Entry, bool) {
	s.mu.RLock()
	e, ok := s.mem[key]
	s.mu.RUnlock()
	if ok {
		return e, true
	}
	if s.dir == "" {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, keyName(key)))
	if err != nil {
		return nil, false
	}
	var de Entry
	if err := json.Unmarshal(raw, &de); err != nil || de.Key != key {
		return nil, false
	}
	s.remember(&de)
	return &de, true
}

func (s *Store) remember(e *Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mem[e.Key] = e
	if len(s.mem) > s.maxMem {
		// Drop approximately half of the in-memory index. Disk remains the
		// authoritative snapshot store.
		n := 0
		for k := range s.mem {
			delete(s.mem, k)
			n++
			if n >= s.maxMem/2 {
				break
			}
		}
	}
}

func (s *Store) put(key, generatedAt string, value any) (*Entry, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	e := &Entry{Key: key, FetchedAt: time.Now().UTC(), GeneratedAt: generatedAt, Value: raw}
	s.remember(e)
	if s.dir == "" {
		return e, nil
	}
	body, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(s.dir, ".snapshot-*")
	if err != nil {
		return e, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return e, err
	}
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return e, err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return e, err
	}
	if err := tmp.Close(); err != nil {
		return e, err
	}
	if err := os.Rename(tmpName, filepath.Join(s.dir, keyName(key))); err != nil {
		return e, err
	}
	return e, nil
}

func (s *Store) Stats() Stats {
	st := Stats{Dir: s.dir}
	s.mu.RLock()
	st.Entries = len(s.mem)
	s.mu.RUnlock()
	if s.dir == "" {
		return st
	}
	var entries int
	var bytes int64
	_ = filepath.WalkDir(s.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			entries++
			bytes += info.Size()
		}
		return nil
	})
	st.Entries = entries
	st.Bytes = bytes
	return st
}

// Fetch returns a value, preferring a fresh upstream response. On error it
// returns the most recent snapshot if it is within spec.MaxStale; callers can
// inspect Meta.Err and Meta.Source to label the result.
func Fetch[T any](ctx context.Context, s *Store, key string, spec Spec, fn func(context.Context) (T, string, error)) (T, Meta, error) {
	var zero T

	if spec.TTL > 0 {
		if e, ok := s.get(key); ok && time.Since(e.FetchedAt) <= spec.TTL {
			var v T
			if err := json.Unmarshal(e.Value, &v); err == nil {
				return v, Meta{Source: "fresh", FetchedAt: e.FetchedAt, GeneratedAt: e.GeneratedAt}, nil
			}
		}
	}

	raw, err, _ := s.group.Do(key, func() (any, error) {
		v, generatedAt, err := fn(ctx)
		if err != nil {
			return nil, err
		}
		e, werr := s.put(key, generatedAt, v)
		if werr != nil {
			s.log.Warn("cache write failed", "key", key, "err", werr)
			// A cache write failure must not fail an otherwise successful read.
			return &Entry{Key: key, FetchedAt: time.Now().UTC(), GeneratedAt: generatedAt, Value: mustMarshal(v)}, nil
		}
		return e, nil
	})
	if err == nil {
		e, ok := raw.(*Entry)
		if !ok {
			return zero, Meta{}, errors.New("cache: unexpected singleflight result")
		}
		var v T
		if uerr := json.Unmarshal(e.Value, &v); uerr != nil {
			return zero, Meta{}, fmt.Errorf("cache: decode: %w", uerr)
		}
		return v, Meta{Source: "live", FetchedAt: e.FetchedAt, GeneratedAt: e.GeneratedAt}, nil
	}

	if e, ok := s.get(key); ok {
		maxStale := spec.MaxStale
		if maxStale <= 0 {
			maxStale = 24 * time.Hour
		}
		if time.Since(e.FetchedAt) <= maxStale {
			var v T
			if uerr := json.Unmarshal(e.Value, &v); uerr == nil {
				return v, Meta{Source: "cached", FetchedAt: e.FetchedAt, GeneratedAt: e.GeneratedAt, Err: err}, nil
			}
		}
	}
	return zero, Meta{}, err
}

func mustMarshal(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`null`)
	}
	return raw
}
