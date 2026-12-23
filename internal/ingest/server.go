package ingest

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const healthPath = "/v1/ingest/health"

// Config is the ingestion service process configuration.
type Config struct {
	Addr             string
	Token            string
	Root             string
	Retention        int
	StagingTTL       time.Duration
	ArtifactBytes    int64
	GenerationBytes  int64
	MaxManifestBytes int64
	LogLevel         string
}

func LoadConfig() (Config, error) {
	cfg := Config{
		Addr:             env("GOCHUJANG_INGEST_ADDR", ":8092"),
		Root:             env("GOCHUJANG_INGEST_ROOT", "/data"),
		Retention:        envInt("GOCHUJANG_INGEST_RETENTION", 4),
		ArtifactBytes:    envBytes("GOCHUJANG_INGEST_ARTIFACT_BYTES", 100<<20),
		GenerationBytes:  envBytes("GOCHUJANG_INGEST_GENERATION_BYTES", 1<<30),
		MaxManifestBytes: envBytes("GOCHUJANG_INGEST_MAX_MANIFEST_BYTES", 8<<20),
		LogLevel:         strings.ToLower(env("GOCHUJANG_INGEST_LOG_LEVEL", "info")),
	}
	ttl, err := time.ParseDuration(env("GOCHUJANG_INGEST_STAGING_TTL", "24h"))
	if err != nil || ttl <= 0 {
		return cfg, errors.New("GOCHUJANG_INGEST_STAGING_TTL must be a positive duration")
	}
	cfg.StagingTTL = ttl

	token := strings.TrimSpace(os.Getenv("GOCHUJANG_INGEST_TOKEN"))
	if token == "" {
		if file := strings.TrimSpace(os.Getenv("GOCHUJANG_INGEST_TOKEN_FILE")); file != "" {
			raw, err := os.ReadFile(file)
			if err != nil {
				return cfg, fmt.Errorf("read GOCHUJANG_INGEST_TOKEN_FILE: %w", err)
			}
			token = strings.TrimSpace(string(raw))
		}
	}
	if len(token) < 32 {
		return cfg, errors.New("GOCHUJANG_INGEST_TOKEN is required and must be at least 32 characters")
	}
	cfg.Token = token
	if cfg.Retention < 0 {
		return cfg, errors.New("GOCHUJANG_INGEST_RETENTION must not be negative")
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func envBytes(key string, fallback int64) int64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

// Server is the authenticated ingestion HTTP surface.
type Server struct {
	cfg     Config
	store   *Store
	log     *slog.Logger
	started time.Time
	version string
	commit  string
}

func NewServer(cfg Config, store *Store, log *slog.Logger, version, commit string) *Server {
	return &Server{cfg: cfg, store: store, log: log, started: time.Now().UTC(), version: version, commit: commit}
}

type ctxKey int

const requestIDKey ctxKey = 1

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/ingest/generations", s.handleBegin)
	mux.HandleFunc("GET /v1/ingest/generations/{id}", s.handleGeneration)
	mux.HandleFunc("PUT /v1/ingest/generations/{id}/snapshot", s.handleSnapshot)
	mux.HandleFunc("PUT /v1/ingest/generations/{id}/status", s.handleStatusFile)
	mux.HandleFunc("POST /v1/ingest/generations/{id}/commit", s.handleCommit)
	mux.HandleFunc("PUT /v1/ingest/artifacts/{sha}", s.handleArtifact)
	mux.HandleFunc("GET /v1/ingest/status", s.handleStatus)
	mux.HandleFunc("GET "+healthPath, s.handleHealth)
	mux.HandleFunc("/", s.handleNotFound)

	var h http.Handler = mux
	h = s.withAuth(h)
	h = s.withLogging(h)
	h = s.withRecovery(h)
	h = s.withRequestID(h)
	h = s.withHeaders(h)
	return h
}

func (s *Server) withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if len(id) < 8 || len(id) > 64 {
			var b [8]byte
			if _, err := rand.Read(b[:]); err == nil {
				id = hex.EncodeToString(b[:])
			} else {
				id = fmt.Sprintf("%d", time.Now().UnixNano())
			}
		}
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
	})
}

func requestID(r *http.Request) string {
	if v, ok := r.Context().Value(requestIDKey).(string); ok {
		return v
	}
	return ""
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += n
	return n, err
}

func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		status := sw.status
		if status == 0 {
			status = http.StatusOK
		}
		s.log.Info("request",
			"method", r.Method, "path", r.URL.Path, "status", status,
			"bytes", sw.bytes, "duration_ms", time.Since(start).Milliseconds(),
			"remote", r.RemoteAddr, "request_id", requestID(r))
	})
}

func (s *Server) withRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				s.log.Error("panic", "value", v, "path", r.URL.Path, "request_id", requestID(r))
				s.writeError(w, r, &reqError{Status: 500, Code: "internal_error", Message: "internal error"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// withAuth requires the bearer token for every route except the operational
// health probe. The health body exposes only volume writability.
func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == healthPath {
			next.ServeHTTP(w, r)
			return
		}
		header := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if !strings.HasPrefix(header, prefix) {
			s.writeError(w, r, &reqError{Status: 401, Code: "unauthorized", Message: "missing bearer token"})
			return
		}
		got := strings.TrimSpace(header[len(prefix):])
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.cfg.Token)) != 1 {
			s.writeError(w, r, &reqError{Status: 401, Code: "unauthorized", Message: "invalid bearer token"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleBegin(w http.ResponseWriter, r *http.Request) {
	if !isJSON(r.Header.Get("Content-Type")) {
		s.writeError(w, r, badRequest("unsupported_media_type", "Content-Type must be application/json"))
		return
	}
	body, rerr := readLimited(w, r, s.cfg.MaxManifestBytes)
	if rerr != nil {
		s.writeError(w, r, rerr)
		return
	}
	m, id, rerr := ParseManifest(body)
	if rerr != nil {
		s.writeError(w, r, rerr)
		return
	}
	resp, rerr := s.store.Begin(m, id)
	if rerr != nil {
		s.writeError(w, r, rerr)
		return
	}
	s.writeJSON(w, r, http.StatusOK, resp)
}

func (s *Server) handleGeneration(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !generationPattern.MatchString(id) {
		s.writeError(w, r, badRequest("invalid_generation_id", "generation_id has the wrong shape"))
		return
	}
	resp, rerr := s.store.SnapshotProgress(id)
	if rerr != nil {
		s.writeError(w, r, rerr)
		return
	}
	s.writeJSON(w, r, http.StatusOK, resp)
}

func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	s.handleGenerationFile(w, r, "snapshot")
}

func (s *Server) handleStatusFile(w http.ResponseWriter, r *http.Request) {
	s.handleGenerationFile(w, r, "status")
}

func (s *Server) handleGenerationFile(w http.ResponseWriter, r *http.Request, kind string) {
	id := r.PathValue("id")
	if !generationPattern.MatchString(id) {
		s.writeError(w, r, badRequest("invalid_generation_id", "generation_id has the wrong shape"))
		return
	}
	declared, rerr := declaredSize(r)
	if rerr != nil {
		s.writeError(w, r, rerr)
		return
	}
	body := http.MaxBytesReader(w, r.Body, s.cfg.GenerationBytes+1)
	duplicate, rerr := s.store.StageGenerationFile(r.Context(), id, kind, body, declared, s.cfg.GenerationBytes)
	if rerr != nil {
		s.writeError(w, r, rerr)
		return
	}
	s.writeJSON(w, r, http.StatusOK, map[string]any{
		"state": "received", "generation_id": id, "kind": kind, "duplicate": duplicate,
	})
}

func (s *Server) handleArtifact(w http.ResponseWriter, r *http.Request) {
	sha := r.PathValue("sha")
	if !sha256Pattern.MatchString(sha) {
		s.writeError(w, r, badRequest("invalid_artifact", "artifact path must be a lowercase sha256 hex digest"))
		return
	}
	declared, rerr := declaredSize(r)
	if rerr != nil {
		s.writeError(w, r, rerr)
		return
	}
	body := http.MaxBytesReader(w, r.Body, s.cfg.ArtifactBytes+1)
	duplicate, rerr := s.store.PutArtifact(r.Context(), sha, body, declared)
	if rerr != nil {
		s.writeError(w, r, rerr)
		return
	}
	s.writeJSON(w, r, http.StatusOK, map[string]any{
		"state": "stored", "sha256": sha, "deduplicated": duplicate,
	})
}

func (s *Server) handleCommit(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !generationPattern.MatchString(id) {
		s.writeError(w, r, badRequest("invalid_generation_id", "generation_id has the wrong shape"))
		return
	}
	// The commit body is empty; drain a small amount so the connection is reusable.
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 1<<20))
	res, rerr := s.store.Commit(r.Context(), id)
	if rerr != nil {
		s.writeError(w, r, rerr)
		return
	}
	resp := map[string]any{
		"state": "active", "generation_id": res.GenerationID, "sequence": res.Sequence,
		"activated_at": res.ActivatedAt, "retained": res.Retained,
		"duplicate": res.Duplicate,
	}
	if res.PreviousGenerationID != "" {
		resp["previous_generation_id"] = res.PreviousGenerationID
	}
	s.writeJSON(w, r, http.StatusOK, resp)
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, r, http.StatusOK, s.store.StatusSummary())
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	readable, writable := s.store.Health()
	status := http.StatusOK
	state := "ok"
	if !readable || !writable {
		status = http.StatusServiceUnavailable
		state = "degraded"
	}
	s.writeJSON(w, r, status, map[string]any{
		"status": state, "protocol_version": ProtocolVersion,
		"server_time": time.Now().UTC(), "version": s.version, "commit": s.commit,
		"storage": map[string]bool{"readable": readable, "writable": writable},
	})
}

func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	s.writeError(w, r, &reqError{Status: 404, Code: "not_found", Message: "no such endpoint"})
}

func (s *Server) writeError(w http.ResponseWriter, r *http.Request, e *reqError) {
	body := map[string]any{
		"error": e.Code, "message": e.Message, "request_id": requestID(r),
	}
	for k, v := range e.Extra {
		if _, exists := body[k]; !exists {
			body[k] = v
		}
	}
	s.writeJSON(w, r, e.Status, body)
}

func (s *Server) writeJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(v)
}

func readLimited(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, *reqError) {
	body := http.MaxBytesReader(w, r.Body, limit+1)
	raw, err := io.ReadAll(body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, &reqError{Status: 413, Code: "body_too_large", Message: fmt.Sprintf("manifest exceeds the %d byte limit", limit)}
		}
		return nil, badRequest("malformed_request", "could not read request body")
	}
	if int64(len(raw)) > limit {
		return nil, &reqError{Status: 413, Code: "body_too_large", Message: fmt.Sprintf("manifest exceeds the %d byte limit", limit)}
	}
	return raw, nil
}

func declaredSize(r *http.Request) (int64, *reqError) {
	var x int64 = -1
	if v := strings.TrimSpace(r.Header.Get("X-Gochujang-Size")); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return 0, badRequest("invalid_request", "X-Gochujang-Size must be a non-negative integer")
		}
		x = n
	}
	var cl int64 = -1
	if r.ContentLength >= 0 {
		cl = r.ContentLength
	}
	if x >= 0 && cl >= 0 && x != cl {
		return 0, badRequest("size_mismatch", "X-Gochujang-Size and Content-Length disagree")
	}
	if x >= 0 {
		return x, nil
	}
	if cl >= 0 {
		return cl, nil
	}
	return 0, nil
}

func isJSON(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	return ct == "application/json" || strings.HasSuffix(ct, "+json")
}
