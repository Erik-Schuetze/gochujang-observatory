package web

import (
	"context"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
	"golang.org/x/sync/errgroup"
)

func (s *Server) apiLive(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.Allow(s.clientIP(r)) {
		w.Header().Set("Retry-After", "10")
		s.writeJSON(w, r, http.StatusTooManyRequests, map[string]string{"error": "rate limited"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	start := time.Now()
	var (
		current gochujang.Current
		cmeta   cache.Meta
		cerr    error
		health  *gochujang.Health
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		current, cmeta, cerr = s.loadCurrent(gctx)
		return nil
	})
	g.Go(func() error {
		if v, _, err := s.loadHealth(gctx); err == nil {
			health = &v
		}
		return nil
	})
	_ = g.Wait()
	latency := time.Since(start)

	fresh := s.freshness(ctx, cmeta)
	ops := BuildOps(health, &current, fresh)
	upstreamOK := fresh.Source == "live" || fresh.Source == "fresh"

	var statusData *gochujang.StatusData
	if v, err := gochujang.ParseStatus(current.Status); err == nil {
		statusData = v
	}
	latest := make([]string, 0, 4)
	seen := map[string]bool{}
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			latest = append(latest, id)
		}
	}
	if current.LatestEpisode != nil {
		add(current.LatestEpisode.ID)
	}
	if current.ActiveQuestion != nil {
		add(current.ActiveQuestion.ID)
	}
	if current.Session != nil {
		add(current.Session.ID)
	}
	if current.LastArtifact != nil {
		add(current.LastArtifact.ID)
	}

	var lastAction any
	if statusData != nil && statusData.LastAction != nil {
		lastAction = statusData.LastAction
	} else if health != nil && health.Gochujang.LastStep != nil {
		lastAction = health.Gochujang.LastStep
	}

	resp := map[string]any{
		"state":       ops.Code,
		"label":       ops.Label,
		"detail":      ops.Detail,
		"active":      ops.Active,
		"source":      fresh.Source,
		"replica":     fresh.IsReplica,
		"checked_at":  formatLiveTime(cmeta.FetchedAt),
		"reported_at": current.StatusExport.GeneratedAt,
		"stale":       current.StatusExport.Stale,
		"last_action": lastAction,
		"counts":      current.Counts,
		"latest_ids":  latest,
		"upstream_ok": upstreamOK,
		"latency_ms":  latency.Milliseconds(),
		"session":     liveSession(current.Session),
		"error_class": liveErrorClass(cerr, cmeta),
	}
	if fresh.Sync != nil {
		resp["replication"] = map[string]any{
			"mode":          fresh.Sync.Mode,
			"available":     fresh.Sync.Available,
			"stale":         fresh.Sync.Stale,
			"generation_id": fresh.Sync.GenerationID,
			"sequence":      fresh.Sync.Sequence,
			"received_at":   fresh.Sync.ReceivedAt,
			"age_seconds":   fresh.Sync.AgeSeconds,
			"status":        "replicated",
		}
	}
	s.writeJSON(w, r, http.StatusOK, resp)
}

func formatLiveTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func liveSession(s *gochujang.Session) any {
	if s == nil {
		return nil
	}
	return map[string]any{
		"id":         s.ID,
		"status":     s.Status,
		"provenance": s.Provenance,
		"started_at": s.StartedAt,
		"ended_at":   s.EndedAt,
	}
}

func liveErrorClass(err error, meta cache.Meta) string {
	if meta.Source == "cached" {
		return "cached"
	}
	if err == nil {
		return ""
	}
	if gochujang.IsAuthError(err) {
		return "auth"
	}
	if gochujang.IsUnavailable(err) {
		return "database_unavailable"
	}
	if strings.Contains(err.Error(), "unreachable") {
		return "offline"
	}
	return "error"
}

// ---------------------------------------------------------------- artifacts

func (s *Server) artifactContent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochujang.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	name := id
	if meta, _, err := s.loadArtifact(ctx, id); err == nil && meta.Name != "" {
		name = meta.Name
	}
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "" || name == "." {
		name = id
	}

	resp, err := s.client.ArtifactContent(ctx, id, r.Header.Get("If-None-Match"))
	if err != nil {
		switch {
		case gochujang.IsNotFound(err):
			http.Error(w, "Artifact unavailable.", http.StatusNotFound)
		case gochujang.IsAuthError(err):
			http.Error(w, "Artifact unavailable.", http.StatusBadGateway)
		default:
			http.Error(w, "Artifact unavailable while Gochujang is unreachable.", http.StatusServiceUnavailable)
		}
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		copyHeader(w, resp, "ETag")
		copyHeader(w, resp, "Last-Modified")
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if resp.StatusCode >= 400 {
		http.Error(w, "Artifact unavailable.", http.StatusBadGateway)
		return
	}

	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}
	inline := inlineSafe(ct)
	disposition := "attachment"
	if inline {
		disposition = "inline"
	} else {
		// Never hand an active or unknown media type to the browser, even with
		// an attachment disposition.  The download keeps the original bytes.
		ct = "application/octet-stream"
	}
	if cd := mime.FormatMediaType(disposition, map[string]string{"filename": name}); cd != "" {
		w.Header().Set("Content-Disposition", cd)
	}
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		// Reject obviously oversized artifacts before starting the stream.
		if n, ok := parseContentLength(cl); ok && n > gochujang.MaxArtifactBytes {
			http.Error(w, "Artifact is too large to proxy.", http.StatusRequestEntityTooLarge)
			return
		}
		w.Header().Set("Content-Length", cl)
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("Accept-Ranges", "none")
	copyHeader(w, resp, "ETag")
	copyHeader(w, resp, "Last-Modified")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.CopyN(w, resp.Body, gochujang.MaxArtifactBytes+1)
}

func copyHeader(w http.ResponseWriter, resp *http.Response, key string) {
	if v := resp.Header.Get(key); v != "" {
		w.Header().Set(key, v)
	}
}

func parseContentLength(s string) (int64, bool) {
	var n int64
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int64(c-'0')
		if n > 1<<40 {
			return n, true
		}
	}
	return n, true
}

func inlineSafe(ct string) bool {
	base := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	switch base {
	case "image/png", "image/jpeg", "image/gif", "image/webp",
		"text/plain", "text/markdown", "text/csv", "text/yaml",
		"application/json", "application/yaml":
		return true
	default:
		return false
	}
}
