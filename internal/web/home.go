package web

import (
	"net/http"
	"sort"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
	"golang.org/x/sync/errgroup"
)

// ------------------------------------------------------------------- home

// HomePage is the exhibition front page. It deliberately carries only the
// records that belong in public view: selected outcomes, notebook entries and
// open investigations. Operational counts live on Status.
type HomePage struct {
	Base
	Exhibition     []Entry
	Notebook       []Entry
	Investigations []gochujang.Question
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		current     gochujang.Current
		cmeta       cache.Meta
		health      *gochujang.Health
		sessions    []gochujang.Session
		episodes    []gochujang.Episode
		notes       []gochujang.Note
		questions   []gochujang.Question
		experiments []gochujang.Experiment
		theories    []gochujang.Theory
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
		v, _, err := s.loadSessions(gctx, gochujang.SessionQuery{ListOptions: gochujang.ListOptions{Limit: 500}})
		if err == nil {
			sessions = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadEpisodes(gctx, gochujang.EpisodeQuery{ListOptions: gochujang.ListOptions{Limit: 24}})
		if err == nil {
			episodes = v.Items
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
		v, _, err := s.loadQuestions(gctx, gochujang.QuestionQuery{ListOptions: gochujang.ListOptions{Limit: 24}})
		if err == nil {
			questions = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadExperiments(gctx, gochujang.ExperimentQuery{ListOptions: gochujang.ListOptions{Limit: 12}})
		if err == nil {
			experiments = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadTheories(gctx, gochujang.TheoryQuery{ListOptions: gochujang.ListOptions{Limit: 12}})
		if err == nil {
			theories = v.Items
		}
		return nil
	})
	_ = g.Wait()

	smap := make(map[string]gochujang.Session, len(sessions))
	for _, v := range sessions {
		smap[v.ID] = v
	}

	exhibition := homeExhibition(episodes, experiments, smap)
	notebook := homeNotebook(episodes, notes, theories, smap, exhibition)
	investigations := homeInvestigations(questions, smap)

	base := s.base(r, "/", "Observatory — gochujang.", "Selected work and recent notebook entries from Gochu's research record.")
	base.Freshness = s.freshness(ctx, cmeta)
	base.Ops = BuildOps(health, &current, base.Freshness)

	s.render(w, r, "home", HomePage{
		Base:           base,
		Exhibition:     exhibition,
		Notebook:       notebook,
		Investigations: investigations,
	})
}

// realEntry reports whether a record came from a real research session. Mock
// and calibration runs are plumbing or instrument tests, not exhibition work.
func realEntry(e Entry) bool {
	return strings.EqualFold(e.Provenance, "real")
}

func isBookkeepingEpisode(e Entry) bool {
	if e.HarnessGenerated || HasTag(e.Tags, "mock") || HasTag(e.Tags, "harness-test") {
		return true
	}
	return strings.EqualFold(e.Outcome, "incomplete") && strings.Contains(strings.ToLower(e.Title), "checkpoint")
}

func homeExhibition(episodes []gochujang.Episode, experiments []gochujang.Experiment, sessions map[string]gochujang.Session) []Entry {
	var items []Entry
	for _, e := range entriesFromEpisodes(episodes, sessions) {
		if !realEntry(e) || isBookkeepingEpisode(e) || strings.TrimSpace(e.Outcome) == "" {
			continue
		}
		items = append(items, e)
	}
	for _, e := range entriesFromExperiments(experiments, sessions) {
		if !realEntry(e) || e.Body == "" || strings.HasPrefix(e.Body, KindLabel("confirmatory")) || strings.HasPrefix(e.Body, KindLabel("exploratory")) {
			continue
		}
		items = append(items, e)
	}
	sort.SliceStable(items, func(i, j int) bool {
		return ParseTime(items[i].Time).After(ParseTime(items[j].Time))
	})
	if len(items) > 3 {
		items = items[:3]
	}
	return items
}

func homeNotebook(episodes []gochujang.Episode, notes []gochujang.Note, theories []gochujang.Theory, sessions map[string]gochujang.Session, exhibition []Entry) []Entry {
	shown := make(map[string]bool, len(exhibition))
	for _, e := range exhibition {
		shown[e.ID] = true
	}
	var items []Entry
	for _, e := range entriesFromNotes(notes, sessions) {
		if realEntry(e) {
			items = append(items, e)
		}
	}
	for _, e := range entriesFromEpisodes(episodes, sessions) {
		if !realEntry(e) || isBookkeepingEpisode(e) || shown[e.ID] {
			continue
		}
		items = append(items, e)
	}
	for _, e := range entriesFromTheories(theories, sessions) {
		if realEntry(e) {
			items = append(items, e)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		return ParseTime(items[i].Time).After(ParseTime(items[j].Time))
	})
	if len(items) > 6 {
		items = items[:6]
	}
	return items
}

func homeInvestigations(questions []gochujang.Question, sessions map[string]gochujang.Session) []gochujang.Question {
	var items []gochujang.Question
	for _, q := range questions {
		if q.Status != "open" || (q.Kind != "formal" && q.Kind != "exploratory") {
			continue
		}
		if q.SessionID == nil {
			continue
		}
		sess, ok := sessions[*q.SessionID]
		if !ok || !strings.EqualFold(sess.Provenance, "real") {
			continue
		}
		items = append(items, q)
	}
	sort.SliceStable(items, func(i, j int) bool {
		return ParseTime(items[i].CreatedAt).After(ParseTime(items[j].CreatedAt))
	})
	if len(items) > 3 {
		items = items[:3]
	}
	return items
}
