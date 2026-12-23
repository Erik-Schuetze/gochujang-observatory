package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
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
	Observations []ObservationView
	Sessions     map[string]gochujang.Session
	Filter       ObservationFilter
	Total        int
	Offset       int
	Limit        int
	HasMore      bool
	PrevOffset   int
	NextOffset   int
	WorldFacets  []Facet
	TrustFacets  []Facet
	WorldOptions []FilterOption
	TrustOptions []FilterOption
	AllCount     int
}

type ObservationPage struct {
	Base
	View     ObservationView
	Session  *gochujang.Session
	Features []Pair
	Params   []Pair
}

func (s *Server) observations(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		all      []gochujang.Observation
		meta     cache.Meta
		sessions map[string]gochujang.Session
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		v, m, err := s.loadObservations(gctx, gochujang.ObservationQuery{ListOptions: gochujang.ListOptions{Limit: 500, Order: "desc"}})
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
	filtered := make([]gochujang.Observation, 0, len(all))
	for _, o := range all {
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

	views := make([]ObservationView, 0, end-offset)
	for _, o := range filtered[offset:end] {
		view := newObservationView(o)
		if o.SessionID != nil {
			if session, ok := sessions[*o.SessionID]; ok {
				view.Mock = strings.EqualFold(session.Provenance, "mock")
			}
		}
		views = append(views, view)
	}
	worldFacets, trustFacets := observationFacets(all)
	worldValues := make([]string, len(worldFacets))
	for i, f := range worldFacets {
		worldValues[i] = f.Value
		target := f.Value
		if target == filter.World {
			target = ""
		}
		f.Href = observationsHref(target, filter.Trust, filter.Session, filter.Action)
		f.Active = f.Value == filter.World
		worldFacets[i] = f
	}
	trustValues := make([]string, len(trustFacets))
	for i, f := range trustFacets {
		trustValues[i] = f.Value
		target := f.Value
		if target == filter.Trust {
			target = ""
		}
		f.Href = observationsHref(filter.World, target, filter.Session, filter.Action)
		f.Active = f.Value == filter.Trust
		trustFacets[i] = f
	}

	base := s.base(r, "/observations", "Field notes — gochujang.", "Recorded observations by world and trust, with parameters and provenance.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "observations", ObservationsPage{
		Base:         base,
		Observations: views,
		Sessions:     sessions,
		Filter:       filter,
		Total:        len(filtered),
		Offset:       offset,
		Limit:        limit,
		HasMore:      end < len(filtered),
		PrevOffset:   max(0, offset-limit),
		NextOffset:   end,
		WorldFacets:  worldFacets,
		TrustFacets:  trustFacets,
		WorldOptions: filterOptions(worldValues, filter.World, WorldLabel),
		TrustOptions: filterOptions(trustValues, filter.Trust, TrustLabel),
		AllCount:     len(all),
	})
}

func (s *Server) observation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochujang.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	obs, meta, err := s.loadObservation(ctx, id)
	if err != nil {
		if gochujang.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The observation could not be loaded.")
		return
	}
	var session *gochujang.Session
	if obs.SessionID != nil {
		if v, _, err := s.loadSession(ctx, *obs.SessionID); err == nil {
			session = &v
		}
	}
	view := newObservationView(obs)
	if session != nil && strings.EqualFold(session.Provenance, "mock") {
		view.Mock = true
	}
	base := s.base(r, "/observations/"+id, "Field note — gochujang.", view.Headline)
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "observation", ObservationPage{
		Base:     base,
		View:     view,
		Session:  session,
		Features: gochuPairs(obs.Features),
		Params:   gochuPairs(obs.Params),
	})
}
