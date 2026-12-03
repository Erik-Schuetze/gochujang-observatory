package web

import (
	"html/template"
	"net/http"
	"sort"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/chart"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochu"
	"golang.org/x/sync/errgroup"
)

// -------------------------------------------------------------- investigations

type ThreadCard struct {
	Thread      gochu.ThreadSummary
	Session     *gochu.Session
	Calibration bool
}

type InvestigationListPage struct {
	Base
	Threads []ThreadCard
}

type InvestigationPage struct {
	Base
	Thread        gochu.Thread
	Session       *gochu.Session
	Episodes      []gochu.Episode
	Notes         []gochu.Note
	Calibration   bool
	NextStep      string
	NextStepModel bool
	Chart         template.HTML
	OriginEmpty   bool
}

func (s *Server) investigations(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		threads  []gochu.ThreadSummary
		meta     cache.Meta
		sessions map[string]gochu.Session
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		v, m, err := s.loadThreads(gctx, gochu.ListOptions{Limit: 500})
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
		if v, m, err := s.loadQuestions(ctx, gochu.QuestionQuery{ListOptions: gochu.ListOptions{Limit: 500}}); err == nil {
			meta = m
			for _, q := range v.Items {
				threads = append(threads, gochu.ThreadSummary{Question: q})
			}
		}
	}

	cards := make([]ThreadCard, 0, len(threads))
	for _, t := range threads {
		var sess *gochu.Session
		if t.Question.SessionID != nil {
			if v, ok := sessions[*t.Question.SessionID]; ok {
				sess = &v
			}
		}
		cards = append(cards, ThreadCard{Thread: t, Session: sess, Calibration: t.Question.Scope != nil && strings.Contains(strings.ToLower(*t.Question.Scope), "synthetic")})
	}
	sort.Slice(cards, func(i, j int) bool {
		return ParseTime(cards[i].Thread.Question.CreatedAt).After(ParseTime(cards[j].Thread.Question.CreatedAt))
	})

	base := s.base(r, "/investigations", "Investigations — gochu.", "Permanent pages for Gochu's research questions and the evidence attached to them.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "investigations", InvestigationListPage{Base: base, Threads: cards})
}

func (s *Server) investigation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochu.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	thread, meta, err := s.loadThread(ctx, id)
	if err != nil {
		if gochu.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The investigation could not be loaded.")
		return
	}

	var (
		session  *gochu.Session
		episodes []gochu.Episode
		notes    []gochu.Note
		allObs   []gochu.Observation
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
			if v, _, err := s.loadEpisodes(gctx, gochu.EpisodeQuery{SessionID: sid, ListOptions: gochu.ListOptions{Limit: 100}}); err == nil {
				episodes = v.Items
			}
			return nil
		})
		g.Go(func() error {
			if v, _, err := s.loadNotes(gctx, gochu.NoteQuery{SessionID: sid, ListOptions: gochu.ListOptions{Limit: 100}}); err == nil {
				notes = v.Items
			}
			return nil
		})
	}
	g.Go(func() error {
		if v, _, err := s.loadObservations(gctx, gochu.ObservationQuery{World: "synthetic", Action: "probe", ListOptions: gochu.ListOptions{Limit: 500}}); err == nil {
			allObs = v.Items
		}
		return nil
	})
	_ = g.Wait()

	calibration := hasSyntheticOrigin(thread.OriginObservations)
	nextStep := ""
	nextModel := false
	sort.Slice(episodes, func(i, j int) bool { return ParseTime(episodes[i].CreatedAt).After(ParseTime(episodes[j].CreatedAt)) })
	for _, e := range episodes {
		if e.CausalSummary != nil && strings.TrimSpace(*e.CausalSummary) != "" {
			nextStep = *e.CausalSummary
			nextModel = !HasTag(e.Tags, "harness-generated")
			break
		}
	}
	points, series := probePoints(allObs)

	base := s.base(r, "/investigations/"+id, truncatePlain(thread.Question.Text, 70)+" — gochu.", truncatePlain(thread.Question.Text, 155))
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "investigation", InvestigationPage{
		Base:          base,
		Thread:        thread,
		Session:       session,
		Episodes:      episodes,
		Notes:         notes,
		Calibration:   calibration,
		NextStep:      nextStep,
		NextStepModel: nextModel,
		Chart:         chart.ProbeFigure(points, series),
		OriginEmpty:   len(thread.OriginObservations) == 0,
	})
}
