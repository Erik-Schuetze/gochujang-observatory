package web

import (
	"net/http"
	"sort"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

type SessionsPage struct {
	Base
	Sessions []SessionRow
}

type SessionRow struct {
	Session         gochujang.Session
	Title           string
	StatusLabel     string
	ProvenanceLabel string
}

func (s *Server) sessions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		sessions []gochujang.Session
		meta     cache.Meta
	)
	if v, m, err := s.loadSessions(ctx, gochujang.SessionQuery{ListOptions: gochujang.ListOptions{Limit: 500}}); err == nil {
		sessions, meta = v.Items, m
	}
	rows := sessionRows(sessions)

	base := s.base(r, "/sessions", "Sessions — gochujang.", "Gochujang sessions in the order they ran.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "sessions", SessionsPage{Base: base, Sessions: rows})
}

func sessionRows(items []gochujang.Session) []SessionRow {
	sorted := append([]gochujang.Session(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return ParseTime(sorted[i].StartedAt).After(ParseTime(sorted[j].StartedAt))
	})
	rows := make([]SessionRow, 0, len(sorted))
	for _, sess := range sorted {
		rows = append(rows, SessionRow{
			Session:         sess,
			Title:           sessionDisplayTitle(sess, nil),
			StatusLabel:     StatusLabel(sess.Status),
			ProvenanceLabel: ProvenanceLabel(sess.Provenance),
		})
	}
	return rows
}
