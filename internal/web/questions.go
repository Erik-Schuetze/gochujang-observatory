package web

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

type QuestionListPage struct {
	Base
	Groups []QuestionGroup
	Total  int
}

type QuestionGroup struct {
	Key   string
	Label string
	Items []QuestionListItem
}

type QuestionListItem struct {
	Question    gochujang.Question
	StatusLabel string
	StatusKey   string
	KindLabel   string
	Session     *gochujang.Session
	Mock        bool
}

func (s *Server) questions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		questions []gochujang.Question
		meta      cache.Meta
	)
	if v, m, err := s.loadQuestions(ctx, gochujang.QuestionQuery{ListOptions: gochujang.ListOptions{Limit: 500}}); err == nil {
		questions, meta = v.Items, m
	}

	base := s.base(r, "/questions", "Questions — gochujang.", "The questions Gochu has recorded and their current status.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "questions", QuestionListPage{
		Base:   base,
		Groups: groupQuestions(questions, nil),
		Total:  len(questions),
	})
}

func questionStatusKey(status string) string {
	s := strings.ToLower(strings.TrimSpace(status))
	switch s {
	case "open", "parked", "resolved", "closed":
		return s
	case "":
		return "unrecorded"
	default:
		return s
	}
}

func questionGroupLabel(key string) string {
	switch key {
	case "open":
		return "Open questions"
	case "parked":
		return "Parked questions"
	case "resolved":
		return "Resolved questions"
	case "closed":
		return "Closed questions"
	case "unrecorded":
		return "Status unrecorded"
	default:
		label := Humanize(key)
		if label != "" {
			label = strings.ToUpper(label[:1]) + label[1:]
		}
		return label + " questions"
	}
}

func groupQuestions(items []gochujang.Question, sessions map[string]gochujang.Session) []QuestionGroup {
	order := []string{"open", "parked", "resolved", "closed", "unrecorded"}
	byKey := map[string][]QuestionListItem{}
	var other []string
	for _, q := range items {
		key := questionStatusKey(q.Status)
		if _, ok := byKey[key]; !ok {
			byKey[key] = nil
			switch key {
			case "open", "parked", "resolved", "closed", "unrecorded":
			default:
				other = append(other, key)
			}
		}
		item := QuestionListItem{
			Question:    q,
			StatusLabel: StatusLabel(q.Status),
			StatusKey:   key,
			KindLabel:   KindLabel(q.Kind),
		}
		if q.SessionID != nil {
			if sess, ok := sessions[*q.SessionID]; ok {
				s := sess
				item.Session = &s
				item.Mock = strings.EqualFold(s.Provenance, "mock")
			}
		}
		byKey[key] = append(byKey[key], item)
	}
	sort.Strings(other)
	order = append(order, other...)
	groups := make([]QuestionGroup, 0, len(byKey))
	for _, key := range order {
		groupItems := byKey[key]
		if len(groupItems) == 0 {
			continue
		}
		sort.SliceStable(groupItems, func(i, j int) bool {
			return ParseTime(groupItems[i].Question.CreatedAt).After(ParseTime(groupItems[j].Question.CreatedAt))
		})
		groups = append(groups, QuestionGroup{Key: key, Label: questionGroupLabel(key), Items: groupItems})
	}
	return groups
}

type QuestionPage struct {
	Base
	Question    gochujang.Question
	Session     *gochujang.Session
	StatusLabel string
	KindLabel   string
	OriginIDs   []string
	Events      []QuestionEventView
	Conclusions []QuestionConclusionView
	Mock        bool
}

type QuestionEventView struct {
	Event         string
	FromStatus    string
	ToStatus      string
	HasTransition bool
	Note          string
	Evidence      json.RawMessage
	CreatedAt     string
}

type QuestionConclusionView struct {
	Text      string
	ToStatus  string
	Evidence  json.RawMessage
	CreatedAt string
}

func (s *Server) question(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochujang.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	q, meta, err := s.loadQuestion(ctx, id)
	if err != nil {
		if gochujang.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The question could not be loaded.")
		return
	}
	var session *gochujang.Session
	if q.SessionID != nil {
		if v, _, err := s.loadSession(ctx, *q.SessionID); err == nil {
			session = &v
		}
	}
	originIDs := questionOriginIDs(q.Origin)
	events := questionEvents(q)
	conclusions := questionConclusions(q)
	mock := session != nil && strings.EqualFold(session.Provenance, "mock")

	base := s.base(r, "/questions/"+id, truncatePlain(q.Text, 70)+" — gochujang.", truncatePlain(q.Text, 155))
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "question", QuestionPage{
		Base:        base,
		Question:    q,
		Session:     session,
		StatusLabel: StatusLabel(q.Status),
		KindLabel:   KindLabel(q.Kind),
		OriginIDs:   originIDs,
		Events:      events,
		Conclusions: conclusions,
		Mock:        mock,
	})
}

func questionOriginIDs(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var origin gochujang.Origin
	if err := json.Unmarshal(raw, &origin); err == nil && len(origin.ObservationIDs) > 0 {
		return origin.ObservationIDs
	}
	var ids []string
	if err := json.Unmarshal(raw, &ids); err == nil {
		return ids
	}
	return nil
}

func questionEvents(q gochujang.Question) []QuestionEventView {
	events := q.LifecycleEvents
	if len(events) == 0 {
		events = q.StatusHistory
	}
	seen := map[string]bool{}
	out := make([]QuestionEventView, 0, len(events))
	for _, e := range events {
		if e.ID != "" {
			if seen[e.ID] {
				continue
			}
			seen[e.ID] = true
		}
		view := QuestionEventView{
			Event:     Humanize(e.Event),
			Note:      strings.TrimSpace(deref(e.Note)),
			Evidence:  e.Evidence,
			CreatedAt: e.CreatedAt,
		}
		if view.Event == "" {
			view.Event = "status event"
		}
		if e.FromStatus != nil {
			view.FromStatus = StatusLabel(*e.FromStatus)
		}
		if e.ToStatus != "" {
			view.ToStatus = StatusLabel(e.ToStatus)
		}
		view.HasTransition = view.FromStatus != "" || view.ToStatus != ""
		out = append(out, view)
	}
	return out
}

func questionConclusions(q gochujang.Question) []QuestionConclusionView {
	events := q.Conclusions
	if len(events) == 0 && q.LatestConclusion != nil {
		events = []gochujang.QuestionEvent{*q.LatestConclusion}
	}
	seen := map[string]bool{}
	out := make([]QuestionConclusionView, 0, len(events))
	for _, e := range events {
		if e.ID != "" {
			if seen[e.ID] {
				continue
			}
			seen[e.ID] = true
		}
		out = append(out, QuestionConclusionView{
			Text:      strings.TrimSpace(deref(e.Note)),
			ToStatus:  StatusLabel(e.ToStatus),
			Evidence:  e.Evidence,
			CreatedAt: e.CreatedAt,
		})
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}
