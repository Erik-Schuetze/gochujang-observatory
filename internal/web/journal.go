package web

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochu"
	"golang.org/x/sync/errgroup"
)

// ------------------------------------------------------------------- journal

type Entry struct {
	Type             string
	TypeLabel        string
	ID               string
	Title            string
	Body             string
	Href             string
	Time             string
	Provenance       string
	ProvenanceLabel  string
	Tags             []string
	ModelAuthored    bool
	HarnessGenerated bool
	Outcome          string
	Meta             string
	Count            int
}

type Filter struct {
	Key    string
	Label  string
	Count  int
	Active bool
}

type JournalPage struct {
	Base
	Entries    []Entry
	Filter     string
	Filters    []Filter
	Total      int
	Offset     int
	Limit      int
	HasMore    bool
	PrevOffset int
	NextOffset int
}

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
