package web

import (
	"net/http"
	"strconv"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

type ActivityPage struct {
	Base
	Steps      []gochujang.Step
	Sessions   map[string]gochujang.Session
	SessionID  string
	Kind       string
	Status     string
	Offset     int
	Limit      int
	HasMore    bool
	PrevOffset int
	NextOffset int
}

type ActivityDetailPage struct {
	Base
	Step    gochujang.Step
	Detail  gochujang.StepDetail
	Session *gochujang.Session
}

func (s *Server) activity(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	q := r.URL.Query()
	sessionID := q.Get("session_id")
	kind := q.Get("kind")
	status := q.Get("status")
	offset, _ := strconv.Atoi(q.Get("offset"))
	if offset < 0 {
		offset = 0
	}
	const limit = 100

	steps, meta, err := s.loadActivity(ctx, gochujang.ActivityQuery{
		ListOptions: gochujang.ListOptions{Limit: limit, Offset: offset, Order: "desc"},
		SessionID:   sessionID,
		Kind:        kind,
		Status:      status,
	})
	if err != nil {
		s.renderError(w, r, http.StatusBadGateway, "The raw activity log could not be loaded.")
		return
	}
	sessions := s.sessionMap(ctx)

	base := s.base(r, "/activity", "Activity — gochujang.", "The harness-recorded step trace behind the research record.")
	base.Freshness = Freshness(meta)
	s.render(w, r, "activity", ActivityPage{
		Base:       base,
		Steps:      steps.Items,
		Sessions:   sessions,
		SessionID:  sessionID,
		Kind:       kind,
		Status:     status,
		Offset:     offset,
		Limit:      limit,
		HasMore:    steps.Pagination.HasMore,
		PrevOffset: max(0, offset-limit),
		NextOffset: offset + limit,
	})
}

func (s *Server) activityDetail(w http.ResponseWriter, r *http.Request) {
	raw := r.PathValue("id")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	step, meta, err := s.loadStep(ctx, id)
	if err != nil {
		if gochujang.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The step could not be loaded.")
		return
	}
	var session *gochujang.Session
	if v, _, err := s.loadSession(ctx, step.SessionID); err == nil {
		session = &v
	}
	base := s.base(r, "/activity/"+raw, "Step "+raw+" — gochujang.", "A raw harness step, including model output where recorded.")
	base.Freshness = Freshness(meta)
	s.render(w, r, "activity_detail", ActivityDetailPage{
		Base:    base,
		Step:    step,
		Detail:  gochoParseDetail(step),
		Session: session,
	})
}

func gochoParseDetail(step gochujang.Step) gochujang.StepDetail {
	return gochujang.ParseStepDetail(step)
}
