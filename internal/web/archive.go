package web

import (
	"net/http"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
	"golang.org/x/sync/errgroup"
)

// ---------------------------------------------------------------------- archive

type ArchivePage struct {
	Base
	Memory            *gochujang.Memory
	Search            *gochujang.MemorySearch
	Skills            *gochujang.Skills
	Retrieval         []gochujang.RetrievalEntry
	Notes             []gochujang.Note
	Sessions          []gochujang.Session
	Observations      []gochujang.Observation
	Query             string
	Kinds             string
	Results           []SearchResult
	SearchUnavailable bool

	SessionGroups     []SessionGroup
	ObservationGroups []ObservationGroup
	Stats             []ArchiveStat

	// Sources is the secondary /v1/sources panel. It is nil when the API does
	// not serve the aggregate (older instances), not when it is empty.
	Sources      *gochujang.SourceBreakdown
	SourcesScope string

	// Workshop records recorded in mock or calibration sessions. They stay out
	// of the journal and workshop index but remain reachable here.
	ArchivedExperiments []gochujang.Experiment
	ArchivedArtifacts   []gochujang.Artifact
}

type SearchResult struct {
	Item  gochujang.MemorySearchItem
	Href  string
	Kind  string
	Title string
}

func (s *Server) archive(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	kinds := strings.TrimSpace(r.URL.Query().Get("kinds"))
	if len(query) > 200 {
		query = query[:200]
	}

	var (
		memory       *gochujang.Memory
		skills       *gochujang.Skills
		retrieval    []gochujang.RetrievalEntry
		notes        []gochujang.Note
		sessions     []gochujang.Session
		observations []gochujang.Observation
		experiments  []gochujang.Experiment
		artifacts    []gochujang.Artifact
		search       *gochujang.MemorySearch
		sources      *gochujang.SourceBreakdown
		meta         cache.Meta
	)
	includeMock := true
	includeSynthetic := true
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
		v, _, err := s.loadRetrieval(gctx, gochujang.RetrievalQuery{ListOptions: gochujang.ListOptions{Limit: 50}})
		if err == nil {
			retrieval = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadNotes(gctx, gochujang.NoteQuery{ListOptions: gochujang.ListOptions{Limit: 100}, IncludeMock: &includeMock})
		if err == nil {
			notes = v.Items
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
		v, _, err := s.loadObservations(gctx, gochujang.ObservationQuery{
			ListOptions:      gochujang.ListOptions{Limit: 500, Order: "desc"},
			IncludeMock:      &includeMock,
			IncludeSynthetic: &includeSynthetic,
		})
		if err == nil {
			observations = v.Items
		}
		return nil
	})
	g.Go(func() error {
		if v, _, err := s.loadExperiments(gctx, gochujang.ExperimentQuery{ListOptions: gochujang.ListOptions{Limit: 500}, IncludeMock: &includeMock}); err == nil {
			experiments = v.Items
		}
		return nil
	})
	g.Go(func() error {
		if v, _, err := s.loadArtifacts(gctx, gochujang.ArtifactQuery{ListOptions: gochujang.ListOptions{Limit: 500}, IncludeMock: &includeMock}); err == nil {
			artifacts = v.Items
		}
		return nil
	})
	g.Go(func() error {
		// The archive panel deliberately includes mock and calibration rows so
		// the provenance ledger describes the whole record.
		v, _, err := s.loadSources(gctx, gochujang.SourceQuery{IncludeMock: true, IncludeSynthetic: true, Limit: 10})
		if err == nil {
			sources = &v
		} else if !gochujang.IsNotFound(err) {
			return nil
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
			results = append(results, SearchResult{
				Item:  item,
				Href:  memoryHref(item),
				Kind:  searchKindLabel(memoryKind(item)),
				Title: searchResultTitle(item),
			})
		}
	}

	sessionIndex := make(map[string]gochujang.Session, len(sessions))
	for _, session := range sessions {
		sessionIndex[session.ID] = session
	}
	archivedExperiments := filterArchivalExperiments(experiments, sessionIndex)
	archivedArtifacts := filterArchivalArtifacts(artifacts, sessionIndex)

	base := s.base(r, "/archive", "Archive — gochujang.", "Search the complete record and browse raw sessions, observations, calibration measurements and retrieval history.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "archive", ArchivePage{
		Base:                base,
		Memory:              memory,
		Search:              search,
		Skills:              skills,
		Retrieval:           retrieval,
		Notes:               notes,
		Sessions:            sessions,
		Observations:        observations,
		Query:               query,
		Kinds:               kinds,
		Results:             results,
		SearchUnavailable:   query != "" && search == nil,
		SessionGroups:       archiveSessionGroups(sessions),
		ObservationGroups:   archiveObservationGroups(observations, sessionIndex),
		Stats:               archiveStats(sessions, observations, notes, retrieval),
		Sources:             sources,
		SourcesScope:        sourcesScopeLabel(sources),
		ArchivedExperiments: archivedExperiments,
		ArchivedArtifacts:   archivedArtifacts,
	})
}

func memoryHref(item gochujang.MemorySearchItem) string {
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
