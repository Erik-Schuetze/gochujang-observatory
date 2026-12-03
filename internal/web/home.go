package web

import (
	"net/http"
	"sort"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochu"
	"golang.org/x/sync/errgroup"
)

// ------------------------------------------------------------------- home

type HomePage struct {
	Base
	Current        *gochu.Current
	Status         *gochu.StatusData
	Health         *gochu.Health
	Question       *gochu.Question
	Thread         *gochu.Thread
	Latest         []Entry
	OpenQuestions  []gochu.Question
	Counts         map[string]int
	Evidence       map[string]int
	Session        *gochu.Session
	Episode        *gochu.Episode
	Calibration    bool
	HasExperiments bool
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		current   gochu.Current
		cmeta     cache.Meta
		health    *gochu.Health
		episodes  []gochu.Episode
		notes     []gochu.Note
		questions []gochu.Question
		sessions  []gochu.Session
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
		v, _, err := s.loadEpisodes(gctx, gochu.EpisodeQuery{ListOptions: gochu.ListOptions{Limit: 12}})
		if err == nil {
			episodes = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadNotes(gctx, gochu.NoteQuery{ListOptions: gochu.ListOptions{Limit: 12}})
		if err == nil {
			notes = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadQuestions(gctx, gochu.QuestionQuery{ListOptions: gochu.ListOptions{Limit: 12}})
		if err == nil {
			questions = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadSessions(gctx, gochu.SessionQuery{ListOptions: gochu.ListOptions{Limit: 12}})
		if err == nil {
			sessions = v.Items
		}
		return nil
	})
	_ = g.Wait()

	base := s.base(r, "/", "gochu. — an observatory for an artificial naturalist", "A read-only window into Gochu's ongoing research: questions, observations, experiments and artifacts.")
	base.Freshness = s.freshness(ctx, cmeta)
	base.Ops = BuildOps(health, &current, base.Freshness)

	var status *gochu.StatusData
	if parsed, err := gochu.ParseStatus(current.Status); err == nil {
		status = parsed
	}
	counts := current.Counts
	if len(counts) == 0 && status != nil {
		counts = status.Counts
	}
	evidence := current.EvidenceBalance
	if len(evidence) == 0 && status != nil {
		evidence = status.EvidenceBalance
	}

	question := current.ActiveQuestion
	if question == nil && len(current.OpenQuestions) > 0 {
		question = &current.OpenQuestions[0]
	}
	if question == nil && len(questions) > 0 {
		question = &questions[0]
	}

	var thread *gochu.Thread
	calibration := false
	if question != nil {
		if v, _, err := s.loadThread(ctx, question.ID); err == nil {
			thread = &v
			calibration = hasSyntheticOrigin(v.OriginObservations)
		}
	}

	smap := make(map[string]gochu.Session, len(sessions))
	for _, v := range sessions {
		smap[v.ID] = v
	}
	latest := append([]Entry{}, entriesFromEpisodes(episodes, smap)...)
	latest = append(latest, entriesFromNotes(notes, smap)...)
	latest = append(latest, entriesFromQuestions(questions, smap)...)
	latest = append(latest, entriesFromSessions(sessions)...)
	sort.Slice(latest, func(i, j int) bool { return ParseTime(latest[i].Time).After(ParseTime(latest[j].Time)) })
	if len(latest) > 5 {
		latest = latest[:5]
	}

	hasExperiments := counts["experiments"] > 0
	s.render(w, r, "home", HomePage{
		Base:           base,
		Current:        &current,
		Status:         status,
		Health:         health,
		Question:       question,
		Thread:         thread,
		Latest:         latest,
		OpenQuestions:  current.OpenQuestions,
		Counts:         counts,
		Evidence:       evidence,
		Session:        current.Session,
		Episode:        current.LatestEpisode,
		Calibration:    calibration,
		HasExperiments: hasExperiments,
	})
}
