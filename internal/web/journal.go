package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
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
	Tier             string
}

type Filter struct {
	Key    string
	Label  string
	Count  int
	Active bool
}

type JournalPage struct {
	Base
	Entries      []Entry
	LogEntries   []Entry
	ShowLog      bool
	LogTotal     int
	Filter       string
	Filters      []Filter
	Total        int
	Offset       int
	Limit        int
	HasMore      bool
	PrevOffset   int
	NextOffset   int
	EmptyMessage string
}

func (s *Server) journal(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		sessions     []gochujang.Session
		episodes     []gochujang.Episode
		notes        []gochujang.Note
		questions    []gochujang.Question
		observations []gochujang.Observation
		experiments  []gochujang.Experiment
		artifacts    []gochujang.Artifact
		theories     []gochujang.Theory
		revisions    []gochujang.Revision
		surprises    []gochujang.Surprise
		meta         cache.Meta
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		v, m, err := s.loadSessions(gctx, gochujang.SessionQuery{ListOptions: gochujang.ListOptions{Limit: 500}})
		if err == nil {
			sessions, meta = v.Items, pick(meta, m)
		}
		return nil
	})
	g.Go(func() error {
		v, m, err := s.loadEpisodes(gctx, gochujang.EpisodeQuery{ListOptions: gochujang.ListOptions{Limit: 500}})
		if err == nil {
			episodes, meta = v.Items, pick(meta, m)
		}
		return nil
	})
	g.Go(func() error {
		v, m, err := s.loadNotes(gctx, gochujang.NoteQuery{ListOptions: gochujang.ListOptions{Limit: 500}})
		if err == nil {
			notes, meta = v.Items, pick(meta, m)
		}
		return nil
	})
	g.Go(func() error {
		v, m, err := s.loadQuestions(gctx, gochujang.QuestionQuery{ListOptions: gochujang.ListOptions{Limit: 500}})
		if err == nil {
			questions, meta = v.Items, pick(meta, m)
		}
		return nil
	})
	g.Go(func() error {
		v, m, err := s.loadObservations(gctx, gochujang.ObservationQuery{ListOptions: gochujang.ListOptions{Limit: 500}})
		if err == nil {
			observations, meta = v.Items, pick(meta, m)
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadExperiments(gctx, gochujang.ExperimentQuery{ListOptions: gochujang.ListOptions{Limit: 500}})
		if err == nil {
			experiments = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadArtifacts(gctx, gochujang.ArtifactQuery{ListOptions: gochujang.ListOptions{Limit: 500}})
		if err == nil {
			artifacts = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadTheories(gctx, gochujang.TheoryQuery{ListOptions: gochujang.ListOptions{Limit: 500}})
		if err == nil {
			theories = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadRevisions(gctx, gochujang.RevisionQuery{ListOptions: gochujang.ListOptions{Limit: 500}})
		if err == nil {
			revisions = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadSurprises(gctx, gochujang.SurpriseQuery{ListOptions: gochujang.ListOptions{Limit: 500}})
		if err == nil {
			surprises = v.Items
		}
		return nil
	})
	_ = g.Wait()

	smap := make(map[string]gochujang.Session, len(sessions))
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
	journalSort(entries)

	research, logEntries := classifyJournalEntries(entries)

	filter := strings.TrimSpace(r.URL.Query().Get("type"))
	if filter == "" {
		filter = "all"
	}
	if _, ok := journalFilterLabels()[filter]; !ok {
		filter = "all"
	}

	all := make([]Entry, 0, len(research)+len(logEntries))
	all = append(all, research...)
	all = append(all, logEntries...)
	journalSort(all)

	counts := make(map[string]int, 8)
	for _, e := range all {
		counts[e.Type]++
	}

	var filtered []Entry
	switch filter {
	case "all":
		filtered = research
	case "log":
		filtered = logEntries
	default:
		for _, e := range all {
			if e.Type == filter {
				filtered = append(filtered, e)
			}
		}
	}

	filters := journalFilters(len(research), len(logEntries), counts, filter)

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

	const logPreview = 6
	showLog := filter == "all" && offset == 0 && len(logEntries) > 0
	logPreviewEntries := logEntries
	if len(logPreviewEntries) > logPreview {
		logPreviewEntries = logPreviewEntries[:logPreview]
	}

	base := s.base(r, "/journal", "Journal — gochujang.", "Research notes, episodes, investigations and experiments in the order Gochu recorded them.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "journal", JournalPage{
		Base:         base,
		Entries:      page,
		LogEntries:   previewEntries(showLog, logPreviewEntries),
		ShowLog:      showLog,
		LogTotal:     len(logEntries),
		Filter:       filter,
		Filters:      filters,
		Total:        len(filtered),
		Offset:       offset,
		Limit:        limit,
		HasMore:      end < len(filtered),
		PrevOffset:   max(0, offset-limit),
		NextOffset:   end,
		EmptyMessage: journalEmptyMessage(filter),
	})
}

func previewEntries(show bool, entries []Entry) []Entry {
	if !show {
		return nil
	}
	return entries
}
