package web

import (
	"net/http"
	"sort"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
	"golang.org/x/sync/errgroup"
)

// ------------------------------------------------------------------- home

// HomePage is the free-mode overview: recent sessions, artifacts and notes,
// open questions and recent observations, alongside live freshness and ops.
type HomePage struct {
	Base
	Sessions     []SessionRow
	Artifacts    []gochujang.Artifact
	Notes        []NoteRow
	Questions    []QuestionListItem
	Observations []gochujang.Observation
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		current      gochujang.Current
		cmeta        cache.Meta
		health       *gochujang.Health
		sessions     []gochujang.Session
		artifacts    []gochujang.Artifact
		notes        []gochujang.Note
		questions    []gochujang.Question
		observations []gochujang.Observation
	)

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		v, m, _ := s.loadCurrent(gctx)
		current, cmeta = v, m
		return nil // a missing current record is rendered as an honest empty state
	})
	g.Go(func() error {
		v, _, err := s.loadHealth(gctx)
		if err == nil {
			health = &v
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadSessions(gctx, gochujang.SessionQuery{ListOptions: gochujang.ListOptions{Limit: 24}})
		if err == nil {
			sessions = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadArtifacts(gctx, gochujang.ArtifactQuery{ListOptions: gochujang.ListOptions{Limit: 24}})
		if err == nil {
			artifacts = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadNotes(gctx, gochujang.NoteQuery{ListOptions: gochujang.ListOptions{Limit: 24}})
		if err == nil {
			notes = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadQuestions(gctx, gochujang.QuestionQuery{ListOptions: gochujang.ListOptions{Limit: 200}})
		if err == nil {
			questions = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadObservations(gctx, gochujang.ObservationQuery{ListOptions: gochujang.ListOptions{Limit: 24}})
		if err == nil {
			observations = v.Items
		}
		return nil
	})
	_ = g.Wait()

	base := s.base(r, "/", "Observatory — gochujang.", "Recent sessions, artifacts, notes, questions and observations from Gochu's free-mode record.")
	base.Freshness = s.freshness(ctx, cmeta)
	base.Ops = BuildOps(health, &current, base.Freshness)

	s.render(w, r, "home", HomePage{
		Base:         base,
		Sessions:     homeSessions(sessions),
		Artifacts:    homeArtifacts(artifacts),
		Notes:        homeNotes(notes),
		Questions:    homeOpenQuestions(questions),
		Observations: homeObservations(observations),
	})
}

func homeSessions(items []gochujang.Session) []SessionRow {
	rows := sessionRows(items)
	if len(rows) > 6 {
		rows = rows[:6]
	}
	return rows
}

func homeArtifacts(items []gochujang.Artifact) []gochujang.Artifact {
	sorted := append([]gochujang.Artifact(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return ParseTime(sorted[i].CreatedAt).After(ParseTime(sorted[j].CreatedAt))
	})
	if len(sorted) > 6 {
		sorted = sorted[:6]
	}
	return sorted
}

func homeNotes(items []gochujang.Note) []NoteRow {
	rows := noteRows(items)
	if len(rows) > 6 {
		rows = rows[:6]
	}
	return rows
}

func homeOpenQuestions(items []gochujang.Question) []QuestionListItem {
	var open []gochujang.Question
	for _, q := range items {
		if q.Status == "open" {
			open = append(open, q)
		}
	}
	sort.SliceStable(open, func(i, j int) bool {
		return ParseTime(open[i].CreatedAt).After(ParseTime(open[j].CreatedAt))
	})
	if len(open) > 6 {
		open = open[:6]
	}
	groups := groupQuestions(open, nil)
	var out []QuestionListItem
	for _, g := range groups {
		out = append(out, g.Items...)
	}
	return out
}

func homeObservations(items []gochujang.Observation) []gochujang.Observation {
	sorted := append([]gochujang.Observation(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return ParseTime(sorted[i].CreatedAt).After(ParseTime(sorted[j].CreatedAt))
	})
	if len(sorted) > 6 {
		sorted = sorted[:6]
	}
	return sorted
}
