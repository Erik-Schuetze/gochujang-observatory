package web

import (
	"net/http"
	"sort"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

type ArtifactsPage struct {
	Base
	Artifacts []gochujang.Artifact
}

type ArtifactPage struct {
	Base
	View ArtifactView
}

func (s *Server) artifacts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		artifacts []gochujang.Artifact
		meta      cache.Meta
	)
	if v, m, err := s.loadArtifacts(ctx, gochujang.ArtifactQuery{ListOptions: gochujang.ListOptions{Limit: 500}}); err == nil {
		artifacts, meta = v.Items, m
	}
	sort.SliceStable(artifacts, func(i, j int) bool {
		return ParseTime(artifacts[i].CreatedAt).After(ParseTime(artifacts[j].CreatedAt))
	})

	base := s.base(r, "/artifacts", "Artifacts — gochujang.", "Files and outputs registered by Gochu's harness.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "artifacts", ArtifactsPage{Base: base, Artifacts: artifacts})
}

func (s *Server) artifact(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochujang.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	a, meta, err := s.loadArtifact(ctx, id)
	if err != nil {
		if gochujang.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The artifact could not be loaded.")
		return
	}
	view := s.artifactView(ctx, a)
	base := s.base(r, "/artifacts/"+id, a.Name+" — gochujang.", view.Summary+" registered in Gochu's record.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "artifact", ArtifactPage{Base: base, View: view})
}
