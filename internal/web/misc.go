package web

import (
	"net/http"
	"net/url"
	"sort"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
	"golang.org/x/sync/errgroup"
)

// ---------------------------------------------------------- sessions and records

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochujang.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	sess, meta, err := s.loadSession(ctx, id)
	if err != nil {
		if gochujang.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The session could not be loaded.")
		return
	}
	var episodes []gochujang.Episode
	var notes []gochujang.Note
	var questions []gochujang.Question
	var obs []gochujang.Observation
	var activity []gochujang.Step
	includeMock := true
	includeSynthetic := true
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		if v, _, err := s.loadEpisodes(gctx, gochujang.EpisodeQuery{SessionID: id, ListOptions: gochujang.ListOptions{Limit: 100}, IncludeMock: &includeMock}); err == nil {
			episodes = v.Items
		}
		return nil
	})
	g.Go(func() error {
		if v, _, err := s.loadNotes(gctx, gochujang.NoteQuery{SessionID: id, ListOptions: gochujang.ListOptions{Limit: 100}, IncludeMock: &includeMock}); err == nil {
			notes = v.Items
		}
		return nil
	})
	g.Go(func() error {
		if v, _, err := s.loadQuestions(gctx, gochujang.QuestionQuery{SessionID: id, ListOptions: gochujang.ListOptions{Limit: 100}, IncludeMock: &includeMock}); err == nil {
			questions = v.Items
		}
		return nil
	})
	g.Go(func() error {
		if v, _, err := s.loadObservations(gctx, gochujang.ObservationQuery{SessionID: id, ListOptions: gochujang.ListOptions{Limit: 500}, IncludeMock: &includeMock, IncludeSynthetic: &includeSynthetic}); err == nil {
			obs = v.Items
		}
		return nil
	})
	g.Go(func() error {
		if v, _, err := s.loadActivity(gctx, gochujang.ActivityQuery{SessionID: id, ListOptions: gochujang.ListOptions{Limit: 20, Order: "desc"}, IncludeMock: &includeMock}); err == nil {
			activity = v.Items
		}
		return nil
	})
	_ = g.Wait()

	heading := sessionDisplayTitle(sess, episodes)
	base := s.base(r, "/sessions/"+id, heading+" — gochujang.", "A recorded Gochujang session.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "session", SessionPage{Base: base, Heading: heading, Session: sess, Episodes: episodes, Notes: notes, Questions: questions, Observations: obs, Activity: activity})
}

func (s *Server) sessionRaw(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochujang.ValidID(id) {
		s.notFound(w, r)
		return
	}
	http.Redirect(w, r, "/activity?session_id="+url.QueryEscape(id), http.StatusFound)
}

func (s *Server) episode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochujang.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	ep, meta, err := s.loadEpisode(ctx, id)
	if err != nil {
		if gochujang.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The episode could not be loaded.")
		return
	}
	var session *gochujang.Session
	if ep.SessionID != nil {
		if v, _, err := s.loadSession(ctx, *ep.SessionID); err == nil {
			session = &v
		}
	}
	base := s.base(r, "/episodes/"+id, ep.Title+" — gochujang.", truncatePlain(ep.Summary, 155))
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "episode", EpisodePage{Base: base, Episode: ep, Session: session})
}

func (s *Server) note(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochujang.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	n, meta, err := s.loadNote(ctx, id)
	if err != nil {
		if gochujang.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The note could not be loaded.")
		return
	}
	var session *gochujang.Session
	if n.SessionID != nil {
		if v, _, err := s.loadSession(ctx, *n.SessionID); err == nil {
			session = &v
		}
	}
	var obs []gochujang.Observation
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

	base := s.base(r, "/notes/"+id, "Research note — gochujang.", "A model-authored research note recorded by the harness.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "note", NotePage{Base: base, Note: n, Session: session, Observations: obs})
}

func (s *Server) theory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochujang.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	t, meta, err := s.loadTheory(ctx, id)
	if err != nil {
		if gochujang.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The theory could not be loaded.")
		return
	}
	var q *gochujang.Question
	if t.QuestionID != nil {
		if v, _, err := s.loadQuestion(ctx, *t.QuestionID); err == nil {
			q = &v
		}
	}
	base := s.base(r, "/theories/"+id, "Theory "+shortID(id)+" — gochujang.", truncatePlain(t.Statement, 155))
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "theory", TheoryPage{Base: base, Theory: t, Question: q})
}

// ------------------------------------------------------------------ static pages

func (s *Server) about(w http.ResponseWriter, r *http.Request) {
	base := s.base(r, "/about", "About — gochujang.", "What Gochu is, what this observatory is, and how to read its records.")
	s.render(w, r, "about", AboutPage{Base: base})
}

// --------------------------------------------------------------- page data

type SessionPage struct {
	Base
	Heading      string
	Session      gochujang.Session
	Episodes     []gochujang.Episode
	Notes        []gochujang.Note
	Questions    []gochujang.Question
	Observations []gochujang.Observation
	Activity     []gochujang.Step
}

type EpisodePage struct {
	Base
	Episode gochujang.Episode
	Session *gochujang.Session
}

type NotePage struct {
	Base
	Note         gochujang.Note
	Session      *gochujang.Session
	Observations []gochujang.Observation
}

type TheoryPage struct {
	Base
	Theory   gochujang.Theory
	Question *gochujang.Question
}

type AboutPage struct{ Base }
type NotFoundPage struct{ Base }
type ErrorPage struct {
	Base
	Message string
}

type MemoryPage struct{ Base }
