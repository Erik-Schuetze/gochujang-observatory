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
	Search            *gochujang.MemorySearch
	Query             string
	Kinds             string
	Results           []SearchResult
	SearchUnavailable bool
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
		search *gochujang.MemorySearch
		meta   cache.Meta
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		v, m, _ := s.loadCurrent(gctx)
		_ = v
		meta = m
		return nil
	})
	if query != "" {
		g.Go(func() error {
			var ks []string
			if kinds != "" {
				for _, k := range strings.Split(kinds, ",") {
					k = strings.TrimSpace(k)
					switch k {
					case "observations", "questions", "episodes", "notes":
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

	base := s.base(r, "/archive", "Search — gochujang.", "Search Gochu's notes, observations, questions and episodes.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "archive", ArchivePage{
		Base:              base,
		Search:            search,
		Query:             query,
		Kinds:             kinds,
		Results:           results,
		SearchUnavailable: query != "" && search == nil,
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
		return "/questions/" + item.ID
	case "episodes":
		return "/episodes/" + item.ID
	case "notes":
		return "/notes/" + item.ID
	default:
		return ""
	}
}
