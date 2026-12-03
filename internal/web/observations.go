package web

import (
	"html/template"
	"net/http"
	"strconv"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/chart"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochu"
	"golang.org/x/sync/errgroup"
)

// ---------------------------------------------------------------- observations

type ObservationFilter struct {
	World   string
	Trust   string
	Session string
	Action  string
}

type ObservationsPage struct {
	Base
	Observations []gochu.Observation
	Sessions     map[string]gochu.Session
	Filter       ObservationFilter
	Total        int
	Offset       int
	Limit        int
	HasMore      bool
	PrevOffset   int
	NextOffset   int
	Chart        template.HTML
	Evidence     map[string]int
}

type ObservationPage struct {
	Base
	Observation gochu.Observation
	Session     *gochu.Session
	Features    []Pair
	Params      []Pair
}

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
