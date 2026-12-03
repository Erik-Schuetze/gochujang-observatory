package web

import (
	"net/http"
	"net/url"
	"sort"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochu"
	"golang.org/x/sync/errgroup"
)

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

// ------------------------------------------------------------------ static pages

func (s *Server) atlas(w http.ResponseWriter, r *http.Request) {
	base := s.base(r, "/atlas", "Atlas — gochu.", "Why the observatory has not drawn an atlas yet.")
	s.render(w, r, "atlas", AtlasPage{Base: base})
}

func (s *Server) about(w http.ResponseWriter, r *http.Request) {
	base := s.base(r, "/about", "About — gochu.", "What Gochu is, what this observatory is, and how to read its records.")
	s.render(w, r, "about", AboutPage{Base: base})
}

// --------------------------------------------------------------- page data

type SessionPage struct {
	Base
	Session      gochu.Session
	Episodes     []gochu.Episode
	Notes        []gochu.Note
	Questions    []gochu.Question
	Observations []gochu.Observation
	Activity     []gochu.Step
}

type EpisodePage struct {
	Base
	Episode gochu.Episode
	Session *gochu.Session
}

type NotePage struct {
	Base
	Note         gochu.Note
	Session      *gochu.Session
	Observations []gochu.Observation
}

type TheoryPage struct {
	Base
	Theory   gochu.Theory
	Question *gochu.Question
}

type AtlasPage struct{ Base }
type AboutPage struct{ Base }
type NotFoundPage struct{ Base }
type ErrorPage struct {
	Base
	Message string
}

type MemoryPage struct{ Base }
