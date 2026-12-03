package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/chart"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochu"
	"golang.org/x/sync/errgroup"
)

func (s *Server) reqCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 12*time.Second)
}

func (s *Server) base(r *http.Request, path, title, description string) Base {
	return newBase(path, title, description, s.cfg.Version, s.cfg.Commit, s.assetVersion())
}

func (s *Server) sessionMap(ctx context.Context) map[string]gochu.Session {
	page, _, err := s.loadSessions(ctx, gochu.SessionQuery{ListOptions: gochu.ListOptions{Limit: 500}})
	if err != nil {
		return map[string]gochu.Session{}
	}
	m := make(map[string]gochu.Session, len(page.Items))
	for _, v := range page.Items {
		m[v.ID] = v
	}
	return m
}

// ------------------------------------------------------------------- home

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

func hasSyntheticOrigin(obs []gochu.Observation) bool {
	for _, o := range obs {
		if o.World == "synthetic" {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------------- journal

func (s *Server) journal(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		sessions     []gochu.Session
		episodes     []gochu.Episode
		notes        []gochu.Note
		questions    []gochu.Question
		observations []gochu.Observation
		experiments  []gochu.Experiment
		artifacts    []gochu.Artifact
		theories     []gochu.Theory
		revisions    []gochu.Revision
		surprises    []gochu.Surprise
		meta         cache.Meta
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		v, m, err := s.loadSessions(gctx, gochu.SessionQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		if err == nil {
			sessions, meta = v.Items, pick(meta, m)
		}
		return nil
	})
	g.Go(func() error {
		v, m, err := s.loadEpisodes(gctx, gochu.EpisodeQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		if err == nil {
			episodes, meta = v.Items, pick(meta, m)
		}
		return nil
	})
	g.Go(func() error {
		v, m, err := s.loadNotes(gctx, gochu.NoteQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		if err == nil {
			notes, meta = v.Items, pick(meta, m)
		}
		return nil
	})
	g.Go(func() error {
		v, m, err := s.loadQuestions(gctx, gochu.QuestionQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		if err == nil {
			questions, meta = v.Items, pick(meta, m)
		}
		return nil
	})
	g.Go(func() error {
		v, m, err := s.loadObservations(gctx, gochu.ObservationQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		if err == nil {
			observations, meta = v.Items, pick(meta, m)
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadExperiments(gctx, gochu.ExperimentQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		if err == nil {
			experiments = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadArtifacts(gctx, gochu.ArtifactQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		if err == nil {
			artifacts = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadTheories(gctx, gochu.TheoryQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		if err == nil {
			theories = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadRevisions(gctx, gochu.RevisionQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		if err == nil {
			revisions = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadSurprises(gctx, gochu.SurpriseQuery{ListOptions: gochu.ListOptions{Limit: 500}})
		if err == nil {
			surprises = v.Items
		}
		return nil
	})
	_ = g.Wait()

	smap := make(map[string]gochu.Session, len(sessions))
	for _, v := range sessions {
		smap[v.ID] = v
	}

	entries := make([]Entry, 0, len(sessions)+len(episodes)+len(notes)+len(questions)+len(experiments)+len(artifacts)+len(theories)+len(revisions)+len(surprises)+8)
	entries = append(entries, entriesFromSessions(sessions)...)
	entries = append(entries, entriesFromEpisodes(episodes, smap)...)
	entries = append(entries, entriesFromNotes(notes, smap)...)
	entries = append(entries, entriesFromQuestions(questions, smap)...)
	entries = append(entries, entriesFromExperiments(experiments, smap)...)
	entries = append(entries, entriesFromArtifacts(artifacts, smap)...)
	entries = append(entries, entriesFromTheories(theories, smap)...)
	entries = append(entries, entriesFromRevisions(revisions, smap)...)
	entries = append(entries, entriesFromSurprises(surprises, smap)...)
	entries = append(entries, observationBatches(observations, smap)...)
	sort.Slice(entries, func(i, j int) bool { return ParseTime(entries[i].Time).After(ParseTime(entries[j].Time)) })

	filter := strings.TrimSpace(r.URL.Query().Get("type"))
	if filter == "" {
		filter = "all"
	}
	counts := map[string]int{"all": len(entries)}
	for _, e := range entries {
		counts[e.Type]++
	}
	filtered := entries
	if filter != "all" {
		filtered = filtered[:0]
		for _, e := range entries {
			if e.Type == filter {
				filtered = append(filtered, e)
			}
		}
	}
	filters := []Filter{
		{Key: "all", Label: "All", Count: counts["all"]},
		{Key: "episode", Label: "Episodes", Count: counts["episode"]},
		{Key: "question", Label: "Questions", Count: counts["question"]},
		{Key: "note", Label: "Notes", Count: counts["note"]},
		{Key: "observations", Label: "Observations", Count: counts["observations"]},
		{Key: "session", Label: "Sessions", Count: counts["session"]},
		{Key: "experiment", Label: "Experiments", Count: counts["experiment"]},
		{Key: "artifact", Label: "Artifacts", Count: counts["artifact"]},
	}
	for i := range filters {
		filters[i].Active = filters[i].Key == filter
	}

	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 {
		offset = 0
	}
	const limit = 20
	end := offset + limit
	if end > len(filtered) {
		end = len(filtered)
	}
	if offset > len(filtered) {
		offset = len(filtered)
		end = offset
	}
	page := filtered[offset:end]

	base := s.base(r, "/journal", "Journal — gochu.", "A chronological account of Gochu's exploration, assembled from canonical research records.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "journal", JournalPage{
		Base:       base,
		Entries:    page,
		Filter:     filter,
		Filters:    filters,
		Total:      len(filtered),
		Offset:     offset,
		Limit:      limit,
		HasMore:    end < len(filtered),
		PrevOffset: max(0, offset-limit),
		NextOffset: end,
	})
}

func pick(current, next cache.Meta) cache.Meta {
	if current.FetchedAt.IsZero() || next.FetchedAt.After(current.FetchedAt) {
		return next
	}
	return current
}

// -------------------------------------------------------------- investigations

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

func truncatePlain(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

// ---------------------------------------------------------------- observations

func (s *Server) observations(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		all      []gochu.Observation
		meta     cache.Meta
		sessions map[string]gochu.Session
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		v, m, err := s.loadObservations(gctx, gochu.ObservationQuery{ListOptions: gochu.ListOptions{Limit: 500, Order: "desc"}})
		if err == nil {
			all, meta = v.Items, m
		}
		return nil
	})
	g.Go(func() error {
		sessions = s.sessionMap(gctx)
		return nil
	})
	_ = g.Wait()

	q := r.URL.Query()
	filter := ObservationFilter{World: q.Get("world"), Trust: q.Get("trust"), Session: q.Get("session_id"), Action: q.Get("action")}
	filtered := make([]gochu.Observation, 0, len(all))
	evidence := map[string]int{}
	for _, o := range all {
		evidence[o.Trust]++
		if filter.World != "" && o.World != filter.World {
			continue
		}
		if filter.Trust != "" && o.Trust != filter.Trust {
			continue
		}
		if filter.Action != "" && o.Action != filter.Action {
			continue
		}
		if filter.Session != "" && (o.SessionID == nil || *o.SessionID != filter.Session) {
			continue
		}
		filtered = append(filtered, o)
	}

	offset, _ := strconv.Atoi(q.Get("offset"))
	if offset < 0 {
		offset = 0
	}
	const limit = 50
	if offset > len(filtered) {
		offset = len(filtered)
	}
	end := offset + limit
	if end > len(filtered) {
		end = len(filtered)
	}
	points, series := probePoints(all)

	base := s.base(r, "/observations", "Field notes — gochu.", "Gochu's recorded observations, with trust, features, parameters and evidence provenance.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "observations", ObservationsPage{
		Base:         base,
		Observations: filtered[offset:end],
		Sessions:     sessions,
		Filter:       filter,
		Total:        len(filtered),
		Offset:       offset,
		Limit:        limit,
		HasMore:      end < len(filtered),
		PrevOffset:   max(0, offset-limit),
		NextOffset:   end,
		Chart:        chart.ProbeFigure(points, series),
		Evidence:     evidence,
	})
}

func (s *Server) observation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochu.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	obs, meta, err := s.loadObservation(ctx, id)
	if err != nil {
		if gochu.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The observation could not be loaded.")
		return
	}
	var session *gochu.Session
	if obs.SessionID != nil {
		if v, _, err := s.loadSession(ctx, *obs.SessionID); err == nil {
			session = &v
		}
	}
	base := s.base(r, "/observations/"+id, "Observation "+shortID(id)+" — gochu.", truncatePlain(obs.Content, 155))
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "observation", ObservationPage{
		Base:        base,
		Observation: obs,
		Session:     session,
		Features:    gochuPairs(obs.Features),
		Params:      gochuPairs(obs.Params),
	})
}

func gochuPairs(raw json.RawMessage) []Pair { return JSONPairs(raw) }

// ---------------------------------------------------------- sessions and records

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochu.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	sess, meta, err := s.loadSession(ctx, id)
	if err != nil {
		if gochu.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The session could not be loaded.")
		return
	}
	var episodes []gochu.Episode
	var notes []gochu.Note
	var questions []gochu.Question
	var obs []gochu.Observation
	var activity []gochu.Step
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		if v, _, err := s.loadEpisodes(gctx, gochu.EpisodeQuery{SessionID: id, ListOptions: gochu.ListOptions{Limit: 100}}); err == nil {
			episodes = v.Items
		}
		return nil
	})
	g.Go(func() error {
		if v, _, err := s.loadNotes(gctx, gochu.NoteQuery{SessionID: id, ListOptions: gochu.ListOptions{Limit: 100}}); err == nil {
			notes = v.Items
		}
		return nil
	})
	g.Go(func() error {
		if v, _, err := s.loadQuestions(gctx, gochu.QuestionQuery{SessionID: id, ListOptions: gochu.ListOptions{Limit: 100}}); err == nil {
			questions = v.Items
		}
		return nil
	})
	g.Go(func() error {
		if v, _, err := s.loadObservations(gctx, gochu.ObservationQuery{SessionID: id, ListOptions: gochu.ListOptions{Limit: 500}}); err == nil {
			obs = v.Items
		}
		return nil
	})
	g.Go(func() error {
		if v, _, err := s.loadActivity(gctx, gochu.ActivityQuery{SessionID: id, ListOptions: gochu.ListOptions{Limit: 20, Order: "desc"}}); err == nil {
			activity = v.Items
		}
		return nil
	})
	_ = g.Wait()

	base := s.base(r, "/sessions/"+id, "Session "+shortID(id)+" — gochu.", "A recorded Gochu session.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "session", SessionPage{Base: base, Session: sess, Episodes: episodes, Notes: notes, Questions: questions, Observations: obs, Activity: activity})
}

func (s *Server) sessionRaw(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochu.ValidID(id) {
		s.notFound(w, r)
		return
	}
	http.Redirect(w, r, "/activity?session_id="+url.QueryEscape(id), http.StatusFound)
}

func (s *Server) episode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochu.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	ep, meta, err := s.loadEpisode(ctx, id)
	if err != nil {
		if gochu.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The episode could not be loaded.")
		return
	}
	var session *gochu.Session
	if ep.SessionID != nil {
		if v, _, err := s.loadSession(ctx, *ep.SessionID); err == nil {
			session = &v
		}
	}
	base := s.base(r, "/episodes/"+id, ep.Title+" — gochu.", truncatePlain(ep.Summary, 155))
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "episode", EpisodePage{Base: base, Episode: ep, Session: session})
}

func (s *Server) note(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochu.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	n, meta, err := s.loadNote(ctx, id)
	if err != nil {
		if gochu.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The note could not be loaded.")
		return
	}
	var session *gochu.Session
	if n.SessionID != nil {
		if v, _, err := s.loadSession(ctx, *n.SessionID); err == nil {
			session = &v
		}
	}
	var obs []gochu.Observation
	g, gctx := errgroup.WithContext(ctx)
	for _, oid := range n.ObservationIDs {
		oid := oid
		g.Go(func() error {
			if v, _, err := s.loadObservation(gctx, oid); err == nil {
				obs = append(obs, v)
			}
			return nil
		})
	}
	_ = g.Wait()
	sort.Slice(obs, func(i, j int) bool { return ParseTime(obs[i].CreatedAt).Before(ParseTime(obs[j].CreatedAt)) })

	base := s.base(r, "/notes/"+id, "Research note — gochu.", "A model-authored research note recorded by the harness.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "note", NotePage{Base: base, Note: n, Session: session, Observations: obs})
}

func (s *Server) theory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochu.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	t, meta, err := s.loadTheory(ctx, id)
	if err != nil {
		if gochu.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The theory could not be loaded.")
		return
	}
	var q *gochu.Question
	if t.QuestionID != nil {
		if v, _, err := s.loadQuestion(ctx, *t.QuestionID); err == nil {
			q = &v
		}
	}
	base := s.base(r, "/theories/"+id, "Theory "+shortID(id)+" — gochu.", truncatePlain(t.Statement, 155))
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "theory", TheoryPage{Base: base, Theory: t, Question: q})
}

// ------------------------------------------------------------------- laboratory

func (s *Server) laboratory(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		experiments []gochu.Experiment
		runs        []gochu.ExperimentRun
		artifacts   []gochu.Artifact
		predictions []gochu.Prediction
		adHocSteps  []gochu.Step
		current     gochu.Current
		meta        cache.Meta
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		v, m, err := s.loadExperiments(gctx, gochu.ExperimentQuery{ListOptions: gochu.ListOptions{Limit: 100}})
		if err == nil {
			experiments, meta = v.Items, pick(meta, m)
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadRuns(gctx, gochu.RunQuery{ListOptions: gochu.ListOptions{Limit: 100}})
		if err == nil {
			runs = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadArtifacts(gctx, gochu.ArtifactQuery{ListOptions: gochu.ListOptions{Limit: 100}})
		if err == nil {
			artifacts = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadPredictions(gctx, gochu.PredictionQuery{ListOptions: gochu.ListOptions{Limit: 100}})
		if err == nil {
			predictions = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadActivity(gctx, gochu.ActivityQuery{Kind: "python_run", ListOptions: gochu.ListOptions{Limit: 50}})
		if err == nil {
			adHocSteps = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, m, err := s.loadCurrent(gctx)
		if err == nil {
			current, meta = v, pick(meta, m)
		}
		return nil
	})
	_ = g.Wait()

	adhoc := make([]AdHocRun, 0, len(adHocSteps))
	for _, st := range adHocSteps {
		detail, _, err := s.loadStep(ctx, st.ID)
		if err != nil {
			continue
		}
		var sess *gochu.Session
		if v, ok := s.sessionMap(ctx)[st.SessionID]; ok {
			sess = &v
		}
		adhoc = append(adhoc, AdHocRun{Step: detail, Session: sess, Detail: gochu.ParseStepDetail(detail)})
	}

	nextStep := ""
	nextModel := false
	if current.LatestEpisode != nil && current.LatestEpisode.CausalSummary != nil {
		nextStep = *current.LatestEpisode.CausalSummary
		nextModel = !HasTag(current.LatestEpisode.Tags, "harness-generated")
	}

	base := s.base(r, "/laboratory", "Laboratory — gochu.", "Gochu's frozen experiments, ad hoc tool runs, artifacts and pre-registered predictions.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "laboratory", LaboratoryPage{
		Base:          base,
		Experiments:   experiments,
		Runs:          runs,
		Artifacts:     artifacts,
		Predictions:   predictions,
		AdHoc:         adhoc,
		OpenQuestion:  current.ActiveQuestion,
		NextStep:      nextStep,
		NextStepModel: nextModel,
	})
}

func (s *Server) experiment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochu.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	exp, meta, err := s.loadExperiment(ctx, id)
	if err != nil {
		if gochu.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The experiment could not be loaded.")
		return
	}
	runs, _, _ := s.loadRuns(ctx, gochu.RunQuery{ExperimentID: id, ListOptions: gochu.ListOptions{Limit: 100}})
	var artifacts []gochu.Artifact
	if exp.SessionID != nil {
		if v, _, err := s.loadArtifacts(ctx, gochu.ArtifactQuery{SessionID: *exp.SessionID, ListOptions: gochu.ListOptions{Limit: 500}}); err == nil {
			for _, a := range v.Items {
				var m struct {
					ExperimentID string `json:"experiment_id"`
				}
				_ = json.Unmarshal(a.Manifest, &m)
				if m.ExperimentID == id {
					artifacts = append(artifacts, a)
				}
			}
		}
	}
	base := s.base(r, "/laboratory/experiments/"+id, exp.Title+" — gochu.", truncatePlain(exp.Title, 155))
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "experiment", ExperimentPage{Base: base, Experiment: exp, Runs: runs.Items, Artifacts: artifacts})
}

func (s *Server) artifact(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochu.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	a, meta, err := s.loadArtifact(ctx, id)
	if err != nil {
		if gochu.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The artifact could not be loaded.")
		return
	}
	base := s.base(r, "/laboratory/artifacts/"+id, a.Name+" — gochu.", "A registered Gochu artifact.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "artifact", ArtifactPage{Base: base, Artifact: a})
}

// ---------------------------------------------------------------------- archive

func (s *Server) archive(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	kinds := strings.TrimSpace(r.URL.Query().Get("kinds"))
	if len(query) > 200 {
		query = query[:200]
	}

	var (
		memory    *gochu.Memory
		skills    *gochu.Skills
		retrieval []gochu.RetrievalEntry
		notes     []gochu.Note
		search    *gochu.MemorySearch
		meta      cache.Meta
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		v, m, err := s.loadMemory(gctx)
		if err == nil {
			memory, meta = &v, m
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadSkills(gctx)
		if err == nil {
			skills = &v
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadRetrieval(gctx, gochu.RetrievalQuery{ListOptions: gochu.ListOptions{Limit: 20}})
		if err == nil {
			retrieval = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadNotes(gctx, gochu.NoteQuery{ListOptions: gochu.ListOptions{Limit: 50}})
		if err == nil {
			notes = v.Items
		}
		return nil
	})
	if query != "" {
		g.Go(func() error {
			var ks []string
			if kinds != "" {
				for _, k := range strings.Split(kinds, ",") {
					k = strings.TrimSpace(k)
					switch k {
					case "observations", "questions", "theories", "episodes", "notes":
						ks = append(ks, k)
					}
				}
			}
			v, m, err := s.loadMemorySearch(gctx, query, ks, 100)
			if err == nil {
				search, meta = &v, pick(meta, m)
			}
			return nil
		})
	}
	_ = g.Wait()

	results := make([]SearchResult, 0)
	if search != nil {
		for _, item := range search.Items {
			results = append(results, SearchResult{Item: item, Href: memoryHref(item), Kind: item.MemoryKind})
		}
	}

	base := s.base(r, "/archive", "Archive — gochu.", "Searchable access to Gochu's accumulated notes, observations, questions, episodes and theories.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "archive", ArchivePage{
		Base:              base,
		Memory:            memory,
		Search:            search,
		Skills:            skills,
		Retrieval:         retrieval,
		Notes:             notes,
		Query:             query,
		Kinds:             kinds,
		Results:           results,
		SearchUnavailable: query != "" && search == nil,
	})
}

func memoryHref(item gochu.MemorySearchItem) string {
	kind := item.MemoryKind
	if kind == "" {
		kind = item.Kind
	}
	switch kind {
	case "observations":
		return "/observations/" + item.ID
	case "questions":
		return "/investigations/" + item.ID
	case "theories":
		return "/theories/" + item.ID
	case "episodes":
		return "/episodes/" + item.ID
	case "notes":
		return "/notes/" + item.ID
	default:
		return ""
	}
}

// -------------------------------------------------------------------- self-model

func (s *Server) selfModel(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	self, meta, err := s.loadSelfModel(ctx)
	if err != nil {
		self = gochu.SelfModel{Available: false, Reason: "The self-model endpoint could not be read."}
	}
	var metrics *gochu.Metrics
	if v, _, err := s.loadMetrics(ctx); err == nil {
		metrics = &v
	}
	base := s.base(r, "/self-model", "Self-model — gochu.", "Gochu's measured capabilities and limitations, distinguished from self-report.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "selfmodel", SelfModelPage{Base: base, Self: self, Metrics: metrics})
}

// ----------------------------------------------------------------------- status

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	start := time.Now()
	health, hmeta, herr := s.loadHealth(ctx)
	latency := time.Since(start)

	statusEnv, _, _ := s.loadStatus(ctx)
	metrics, _, _ := s.loadMetrics(ctx)
	caps, _, _ := s.loadCapabilities(ctx)
	sync, _, _ := s.loadSync(ctx)

	var statusData *gochu.StatusData
	if statusEnv.Status != nil {
		if v, err := gochu.ParseStatus(statusEnv.Status); err == nil {
			statusData = v
		}
	}
	base := s.base(r, "/status", "Status — gochu.", "Operational state, API health, cache and runtime details. Secondary to the research record.")
	base.Freshness = s.freshness(ctx, hmeta)
	if herr != nil && hmeta.Source == "" {
		base.Freshness = s.freshness(ctx, cache.Meta{Err: herr})
	}
	lastErr := ""
	if herr != nil {
		lastErr = upstreamErrorLabel(herr)
	}
	s.render(w, r, "status", StatusPage{
		Base:            base,
		Health:          &health,
		Status:          &statusEnv,
		StatusData:      statusData,
		Metrics:         &metrics,
		Capabilities:    &caps,
		Sync:            sync,
		Cache:           s.store.Stats(),
		UpstreamLatency: latency,
		LastError:       lastErr,
	})
}

// ------------------------------------------------------------------ static pages

func (s *Server) atlas(w http.ResponseWriter, r *http.Request) {
	base := s.base(r, "/atlas", "Atlas — gochu.", "Why the observatory has not drawn an atlas yet.")
	s.render(w, r, "atlas", AtlasPage{Base: base})
}

func (s *Server) about(w http.ResponseWriter, r *http.Request) {
	base := s.base(r, "/about", "About — gochu.", "What Gochu is, what this observatory is, and how to read its records.")
	s.render(w, r, "about", AboutPage{Base: base})
}

// ------------------------------------------------------------- entry builders

func entriesFromSessions(items []gochu.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		summary := ""
		if v.Summary != nil {
			summary = *v.Summary
		}
		out = append(out, Entry{
			Type:            "session",
			TypeLabel:       "Session",
			ID:              v.ID,
			Title:           "Session " + shortID(v.ID),
			Body:            summary,
			Href:            "/sessions/" + v.ID,
			Time:            v.StartedAt,
			Provenance:      v.Provenance,
			ProvenanceLabel: ProvenanceLabel(v.Provenance),
			Meta:            "Mode " + defaultStr(deref(v.Mode), "unknown") + " · " + StatusLabel(v.Status),
		})
	}
	return out
}

func entriesFromEpisodes(items []gochu.Episode, sessions map[string]gochu.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		out = append(out, Entry{
			Type:             "episode",
			TypeLabel:        "Episode",
			ID:               v.ID,
			Title:            v.Title,
			Body:             v.Summary,
			Href:             "/episodes/" + v.ID,
			Time:             v.CreatedAt,
			Provenance:       prov,
			ProvenanceLabel:  ProvenanceLabel(prov),
			Tags:             v.Tags,
			ModelAuthored:    !HasTag(v.Tags, "harness-generated"),
			HarnessGenerated: HasTag(v.Tags, "harness-generated"),
		})
	}
	return out
}

func entriesFromNotes(items []gochu.Note, sessions map[string]gochu.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		out = append(out, Entry{
			Type:            "note",
			TypeLabel:       "Note",
			ID:              v.ID,
			Title:           FirstLine(v.Text),
			Body:            AfterFirstLine(v.Text),
			Href:            "/notes/" + v.ID,
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
			ModelAuthored:   true,
		})
	}
	return out
}

func entriesFromQuestions(items []gochu.Question, sessions map[string]gochu.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		body := KindLabel(v.Kind) + " · " + StatusLabel(v.Status)
		if v.Scope != nil && *v.Scope != "" {
			body += " · " + *v.Scope
		}
		out = append(out, Entry{
			Type:            "question",
			TypeLabel:       "Question",
			ID:              v.ID,
			Title:           v.Text,
			Body:            body,
			Href:            "/investigations/" + v.ID,
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
			ModelAuthored:   true,
		})
	}
	return out
}

func entriesFromExperiments(items []gochu.Experiment, sessions map[string]gochu.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		body := KindLabel(v.Mode) + " · " + StatusLabel(v.Status)
		if v.Conclusion != nil {
			body = *v.Conclusion
		}
		out = append(out, Entry{
			Type:            "experiment",
			TypeLabel:       "Experiment",
			ID:              v.ID,
			Title:           v.Title,
			Body:            body,
			Href:            "/laboratory/experiments/" + v.ID,
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
		})
	}
	return out
}

func entriesFromArtifacts(items []gochu.Artifact, sessions map[string]gochu.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		body := v.Kind
		if v.Size != nil {
			body += " · " + byteCount(*v.Size)
		}
		out = append(out, Entry{
			Type:            "artifact",
			TypeLabel:       "Artifact",
			ID:              v.ID,
			Title:           v.Name,
			Body:            body,
			Href:            "/laboratory/artifacts/" + v.ID,
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
		})
	}
	return out
}

func entriesFromTheories(items []gochu.Theory, sessions map[string]gochu.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		out = append(out, Entry{
			Type:            "theory",
			TypeLabel:       "Theory",
			ID:              v.ID,
			Title:           "Theory v" + strconv.Itoa(v.Version),
			Body:            v.Statement,
			Href:            "/theories/" + v.ID,
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
			ModelAuthored:   true,
		})
	}
	return out
}

func entriesFromRevisions(items []gochu.Revision, sessions map[string]gochu.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		out = append(out, Entry{
			Type:            "revision",
			TypeLabel:       "Revision",
			ID:              v.ID,
			Title:           "Theory revision",
			Body:            v.Reason,
			Href:            "/investigations",
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
		})
	}
	return out
}

func entriesFromSurprises(items []gochu.Surprise, sessions map[string]gochu.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		out = append(out, Entry{
			Type:            "surprise",
			TypeLabel:       "Surprise",
			ID:              v.ID,
			Title:           "Prediction violation",
			Body:            "Classification: " + v.Classification,
			Href:            "/investigations",
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
		})
	}
	return out
}

func observationBatches(items []gochu.Observation, sessions map[string]gochu.Session) []Entry {
	type batch struct {
		session, world, action string
		count                  int
		first, last            string
	}
	batches := map[string]*batch{}
	for _, o := range items {
		sid := ""
		if o.SessionID != nil {
			sid = *o.SessionID
		}
		action := o.Action
		if o.World != "synthetic" {
			action = ""
		}
		key := sid + "|" + o.World + "|" + action
		b, ok := batches[key]
		if !ok {
			b = &batch{session: sid, world: o.World, action: action, first: o.CreatedAt, last: o.CreatedAt}
			batches[key] = b
		}
		b.count++
		if ParseTime(o.CreatedAt).Before(ParseTime(b.first)) {
			b.first = o.CreatedAt
		}
		if ParseTime(o.CreatedAt).After(ParseTime(b.last)) {
			b.last = o.CreatedAt
		}
	}
	out := make([]Entry, 0, len(batches))
	for _, b := range batches {
		prov := ""
		if s, ok := sessions[b.session]; ok {
			prov = s.Provenance
		}
		var body string
		switch {
		case b.world == "synthetic" && b.action == "probe":
			body = fmt.Sprintf("%d synthetic probe draws", b.count)
		case b.world == "local":
			body = fmt.Sprintf("%d local measurements", b.count)
		default:
			body = fmt.Sprintf("%d %s observations", b.count, strings.ReplaceAll(b.world, "_", " "))
		}
		href := "/observations?world=" + url.QueryEscape(b.world)
		if b.action != "" {
			href += "&action=" + url.QueryEscape(b.action)
		}
		if b.session != "" {
			href += "&session_id=" + url.QueryEscape(b.session)
		}
		out = append(out, Entry{
			Type:            "observations",
			TypeLabel:       "Observations",
			Title:           body,
			Body:            WorldLabel(b.world) + " · " + TrustNote(b.world),
			Href:            href,
			Time:            b.last,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
			Count:           b.count,
			Meta:            TimeShort(b.first) + "–" + TimeShort(b.last),
		})
	}
	return out
}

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

func probePoints(items []gochu.Observation) ([]chart.Point, []chart.Series) {
	points := make([]chart.Point, 0, len(items))
	counts := map[string]int{}
	for _, o := range items {
		if o.World != "synthetic" || o.Action != "probe" {
			continue
		}
		var p struct{ X, Y float64 }
		if err := json.Unmarshal(o.Params, &p); err != nil {
			continue
		}
		var f struct{ Y1, Y2 float64 }
		if err := json.Unmarshal(o.Features, &f); err != nil {
			continue
		}
		sid := ""
		if o.SessionID != nil {
			sid = *o.SessionID
		}
		points = append(points, chart.Point{X: p.X, Y: p.Y, Y1: f.Y1, Y2: f.Y2, Session: sid, ID: o.ID})
		counts[sid]++
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	series := make([]chart.Series, 0, len(keys))
	for i, k := range keys {
		class := "probe-dot-a"
		if i%2 == 1 {
			class = "probe-dot-b probe-square"
		}
		series = append(series, chart.Series{Key: k, Label: shortID(k) + " (" + strconv.Itoa(counts[k]) + ")", Class: class})
	}
	return points, series
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
