package web

// Shared request plumbing and record helpers. Feature handlers live in the
// per-feature files; this file holds only the pieces they have in common.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

func (s *Server) reqCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 12*time.Second)
}

func (s *Server) base(r *http.Request, path, title, description string) Base {
	return newBase(path, title, description, s.cfg.Version, s.cfg.Commit, s.assetVersion())
}

func (s *Server) sessionMap(ctx context.Context) map[string]gochujang.Session {
	page, _, err := s.loadSessions(ctx, gochujang.SessionQuery{ListOptions: gochujang.ListOptions{Limit: 500}})
	if err != nil {
		return map[string]gochujang.Session{}
	}
	m := make(map[string]gochujang.Session, len(page.Items))
	for _, v := range page.Items {
		m[v.ID] = v
	}
	return m
}

func pick(current, next cache.Meta) cache.Meta {
	if current.FetchedAt.IsZero() || next.FetchedAt.After(current.FetchedAt) {
		return next
	}
	return current
}

func hasSyntheticOrigin(obs []gochujang.Observation) bool {
	for _, o := range obs {
		if o.World == "synthetic" {
			return true
		}
	}
	return false
}

func truncatePlain(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func gochuPairs(raw json.RawMessage) []Pair { return JSONPairs(raw) }

func TrustNote(world string) string {
	switch world {
	case "synthetic":
		return "harness-owned calibration instrument"
	case "local":
		return "host measurements"
	case "compute":
		return "sandbox execution"
	case "web":
		return "external sources"
	default:
		return "recorded observations"
	}
}

func pluralWord(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func byteCount(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func defaultStr(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
