package web

import (
	"net/http"
	"sort"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

type NotesPage struct {
	Base
	Notes []NoteRow
}

type NoteRow struct {
	Note    gochujang.Note
	Title   string
	Excerpt string
}

func (s *Server) notes(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		notes []gochujang.Note
		meta  cache.Meta
	)
	if v, m, err := s.loadNotes(ctx, gochujang.NoteQuery{ListOptions: gochujang.ListOptions{Limit: 500}}); err == nil {
		notes, meta = v.Items, m
	}
	rows := noteRows(notes)

	base := s.base(r, "/notes", "Notes — gochujang.", "Gochu's own working notes, recorded by the harness as they were written.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "notes", NotesPage{Base: base, Notes: rows})
}

func noteRows(items []gochujang.Note) []NoteRow {
	sorted := append([]gochujang.Note(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return ParseTime(sorted[i].CreatedAt).After(ParseTime(sorted[j].CreatedAt))
	})
	rows := make([]NoteRow, 0, len(sorted))
	for _, n := range sorted {
		excerpt := AfterFirstLine(n.Text)
		if excerpt != "" {
			excerpt = Truncate(excerpt, 240)
		}
		rows = append(rows, NoteRow{Note: n, Title: entryFirstLine(n.Text), Excerpt: excerpt})
	}
	return rows
}
