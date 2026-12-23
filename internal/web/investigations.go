package web

import (
	"net/http"
	"sort"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/chart"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
	"golang.org/x/sync/errgroup"
)

// -------------------------------------------------------------- investigations

type InvestigationListPage struct {
	Base
	Groups []InvestigationGroup
	Total  int
}

func (s *Server) investigations(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		threads  []gochujang.ThreadSummary
		meta     cache.Meta
		sessions map[string]gochujang.Session
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		v, m, err := s.loadThreads(gctx, gochujang.ListOptions{Limit: 500})
		if err == nil {
			threads, meta = v.Items, m
		}
		return nil
	})
	g.Go(func() error {
		sessions = s.sessionMap(gctx)
		return nil
	})
	_ = g.Wait()

	if threads == nil {
		// Fall back to questions if the derived thread index is unavailable.
		if v, m, err := s.loadQuestions(ctx, gochujang.QuestionQuery{ListOptions: gochujang.ListOptions{Limit: 500}}); err == nil {
			meta = m
			for _, q := range v.Items {
				threads = append(threads, gochujang.ThreadSummary{Question: q})
			}
		}
	}

	// Load each thread so the list and the dossier share one set of counts.
	full := make([]gochujang.Thread, len(threads))
	loaded := make([]bool, len(threads))
	tg, tgctx := errgroup.WithContext(ctx)
	tg.SetLimit(8)
	for i := range threads {
		i := i
		id := threads[i].Question.ID
		if id == "" {
			continue
		}
		tg.Go(func() error {
			if v, _, err := s.loadThread(tgctx, id); err == nil {
				full[i], loaded[i] = v, true
			}
			return nil
		})
	}
	_ = tg.Wait()

	items := make([]InvestigationItem, 0, len(threads))
	for i, t := range threads {
		if loaded[i] {
			items = append(items, itemFromThread(full[i], sessions))
			continue
		}
		items = append(items, itemFromSummary(t, sessions))
	}

	base := s.base(r, "/investigations", "Investigations — gochujang.", "The questions Gochu has recorded, with the evidence, hypotheses and experiments attached to each.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "investigations", InvestigationListPage{
		Base:   base,
		Groups: groupInvestigations(items),
		Total:  len(items),
	})
}

func (s *Server) investigation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochujang.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	thread, meta, err := s.loadThread(ctx, id)
	if err != nil {
		if gochujang.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The investigation could not be loaded.")
		return
	}

	var (
		session    *gochujang.Session
		episodes   []gochujang.Episode
		notes      []gochujang.Note
		allObs     []gochujang.Observation
		runs       = make(map[string][]gochujang.ExperimentRun)
		questionID = thread.Question.ID
	)
	g, gctx := errgroup.WithContext(ctx)
	if thread.Question.SessionID != nil {
		sid := *thread.Question.SessionID
		g.Go(func() error {
			if v, _, err := s.loadSession(gctx, sid); err == nil {
				session = &v
			}
			return nil
		})
		g.Go(func() error {
			if v, _, err := s.loadNotes(gctx, gochujang.NoteQuery{SessionID: sid, ListOptions: gochujang.ListOptions{Limit: 100}}); err == nil {
				notes = v.Items
			}
			return nil
		})
	}
	g.Go(func() error {
		if v, _, err := s.loadEpisodes(gctx, gochujang.EpisodeQuery{ListOptions: gochujang.ListOptions{Limit: 500}}); err == nil {
			episodes = v.Items
		}
		return nil
	})
	g.Go(func() error {
		if v, _, err := s.loadObservations(gctx, gochujang.ObservationQuery{World: "synthetic", Action: "probe", ListOptions: gochujang.ListOptions{Limit: 500}}); err == nil {
			allObs = v.Items
		}
		return nil
	})
	for _, exp := range thread.Experiments {
		expID := exp.ID
		g.Go(func() error {
			if v, _, err := s.loadRuns(gctx, gochujang.RunQuery{ExperimentID: expID, ListOptions: gochujang.ListOptions{Limit: 100}}); err == nil {
				runs[expID] = v.Items
			}
			return nil
		})
	}
	_ = g.Wait()

	sessionEpisodes := episodesForSession(episodes, &thread)
	linked := episodesTaggedWith(questionID, episodes)
	linked = excludeEpisodes(linked, sessionEpisodes)

	allEpisodes := make([]gochujang.Episode, 0, len(sessionEpisodes)+len(linked))
	allEpisodes = append(allEpisodes, sessionEpisodes...)
	allEpisodes = append(allEpisodes, linked...)
	sort.SliceStable(allEpisodes, func(i, j int) bool {
		return ParseTime(allEpisodes[i].CreatedAt).After(ParseTime(allEpisodes[j].CreatedAt))
	})

	sort.SliceStable(notes, func(i, j int) bool {
		return ParseTime(notes[i].CreatedAt).After(ParseTime(notes[j].CreatedAt))
	})

	experimentViews := make([]ExperimentView, 0, len(thread.Experiments))
	for _, exp := range thread.Experiments {
		experimentViews = append(experimentViews, newExperimentView(exp, runs[exp.ID]))
	}

	points, series := probePoints(allObs)
	figure := chart.ProbeFigure(points, series)

	calibration := hasSyntheticOrigin(thread.OriginObservations)
	mock := false
	if session != nil {
		mock = strings.EqualFold(session.Provenance, "mock")
	}

	timeline := lifecycleEvents(thread)
	conclusions := conclusionEvents(thread)
	var latestConclusion *ConclusionEventView
	var earlierConclusions []ConclusionEventView
	if len(conclusions) > 0 {
		latest := conclusions[0]
		latestConclusion = &latest
		if len(conclusions) > 1 {
			earlierConclusions = conclusions[1:]
		}
	}

	base := s.base(r, "/investigations/"+id, truncatePlain(thread.Question.Text, 70)+" — gochujang.", truncatePlain(thread.Question.Text, 155))
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "investigation", InvestigationPage{
		Base:                 base,
		Thread:               thread,
		Question:             thread.Question,
		Session:              session,
		SessionEpisodes:      sessionEpisodes,
		LinkedEpisodes:       linked,
		Notes:                noteViews(notes),
		Experiments:          experimentViews,
		Predictions:          newPredictionViews(thread.Predictions),
		Revisions:            thread.Revisions,
		Calibration:          calibration,
		Mock:                 mock,
		StatusKey:            investigationStatusKey(thread.Question.Status),
		StatusLabel:          investigationStatusLabel(thread.Question.Status),
		Counts:               countsFromThread(thread),
		StatusNote:           statusNote(thread.Question, linked),
		NextStep:             nextStepView(allEpisodes),
		Conclusion:           conclusionView(thread.Experiments),
		Chart:                figure,
		HasChart:             figure != "",
		OriginEmpty:          len(thread.OriginObservations) == 0,
		Timeline:             timeline,
		HasTimeline:          len(timeline) > 0,
		LatestConclusion:     latestConclusion,
		EarlierConclusions:   earlierConclusions,
		ConclusionStatusNote: conclusionStatusNote(thread.Question, latestConclusion),
	})
}

func episodesForSession(episodes []gochujang.Episode, thread *gochujang.Thread) []gochujang.Episode {
	if thread.Question.SessionID == nil {
		return nil
	}
	sid := *thread.Question.SessionID
	var out []gochujang.Episode
	for _, e := range episodes {
		if e.SessionID != nil && *e.SessionID == sid {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return ParseTime(out[i].CreatedAt).After(ParseTime(out[j].CreatedAt))
	})
	return out
}

func excludeEpisodes(items []gochujang.Episode, exclude []gochujang.Episode) []gochujang.Episode {
	seen := make(map[string]bool, len(exclude))
	for _, e := range exclude {
		seen[e.ID] = true
	}
	out := make([]gochujang.Episode, 0, len(items))
	for _, e := range items {
		if !seen[e.ID] {
			out = append(out, e)
		}
	}
	return out
}
