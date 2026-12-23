package web

// Investigation dossier shaping. The list and the detail page derive their
// counts from thread data so a cited-observation count cannot drift between
// the two surfaces.

import (
	"encoding/json"
	"html/template"
	"sort"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

type InvestigationCounts struct {
	Origins     int
	Theories    int
	Predictions int
	Experiments int
	Revisions   int
	Children    int
}

func countsFromThread(t gochujang.Thread) InvestigationCounts {
	return InvestigationCounts{
		Origins:     len(t.OriginObservations),
		Theories:    len(t.Theories),
		Predictions: len(t.Predictions),
		Experiments: len(t.Experiments),
		Revisions:   len(t.Revisions),
		Children:    len(t.Children),
	}
}

func countsFromSummary(t gochujang.ThreadSummary) InvestigationCounts {
	return InvestigationCounts{
		Origins:     len(t.OriginObservationIDs),
		Theories:    Count(t.Counts, "theories"),
		Predictions: Count(t.Counts, "predictions"),
		Experiments: Count(t.Counts, "experiments"),
		Children:    Count(t.Counts, "children"),
	}
}

func investigationStatusKey(status string) string {
	s := strings.ToLower(strings.TrimSpace(status))
	switch s {
	case "closed":
		return "concluded"
	case "resolved":
		return "resolved"
	case "open", "parked":
		return s
	case "":
		return "unrecorded"
	default:
		return s
	}
}

func investigationStatusLabel(status string) string {
	key := investigationStatusKey(status)
	switch key {
	case "concluded":
		return "concluded"
	case "open", "parked", "resolved", "unrecorded":
		return key
	default:
		return StatusLabel(key)
	}
}

func investigationGroupLabel(key string) string {
	switch key {
	case "open":
		return "Open questions"
	case "parked":
		return "Parked questions"
	case "concluded":
		return "Concluded questions"
	case "resolved":
		return "Resolved questions"
	case "unrecorded":
		return "Status unrecorded"
	default:
		label := Humanize(key)
		if label != "" {
			label = strings.ToUpper(label[:1]) + label[1:]
		}
		return label
	}
}

type InvestigationItem struct {
	Question    gochujang.Question
	Session     *gochujang.Session
	Mock        bool
	Synthetic   bool
	StatusKey   string
	StatusLabel string
	Counts      InvestigationCounts
}

type InvestigationGroup struct {
	Key   string
	Label string
	Items []InvestigationItem
}

func itemFromThread(t gochujang.Thread, sessions map[string]gochujang.Session) InvestigationItem {
	item := InvestigationItem{
		Question:    t.Question,
		Mock:        false,
		Synthetic:   hasSyntheticOrigin(t.OriginObservations),
		StatusKey:   investigationStatusKey(t.Question.Status),
		StatusLabel: investigationStatusLabel(t.Question.Status),
		Counts:      countsFromThread(t),
	}
	if t.Question.SessionID != nil {
		if s, ok := sessions[*t.Question.SessionID]; ok {
			item.Session = &s
			item.Mock = strings.EqualFold(s.Provenance, "mock")
		}
	}
	return item
}

func itemFromSummary(t gochujang.ThreadSummary, sessions map[string]gochujang.Session) InvestigationItem {
	item := InvestigationItem{
		Question:    t.Question,
		StatusKey:   investigationStatusKey(t.Question.Status),
		StatusLabel: investigationStatusLabel(t.Question.Status),
		Counts:      countsFromSummary(t),
	}
	if t.Question.SessionID != nil {
		if s, ok := sessions[*t.Question.SessionID]; ok {
			item.Session = &s
			item.Mock = strings.EqualFold(s.Provenance, "mock")
		}
	}
	return item
}

func groupInvestigations(items []InvestigationItem) []InvestigationGroup {
	order := []string{"open", "parked", "resolved", "concluded", "unrecorded"}
	byKey := map[string][]InvestigationItem{}
	var other []string
	for _, item := range items {
		key := item.StatusKey
		if _, ok := byKey[key]; !ok {
			byKey[key] = nil
			switch key {
			case "open", "parked", "resolved", "concluded", "unrecorded":
			default:
				other = append(other, key)
			}
		}
		byKey[key] = append(byKey[key], item)
	}
	sort.Strings(other)
	order = append(order, other...)
	groups := make([]InvestigationGroup, 0, len(byKey))
	for _, key := range order {
		items := byKey[key]
		if len(items) == 0 {
			continue
		}
		sort.SliceStable(items, func(i, j int) bool {
			return ParseTime(items[i].Question.CreatedAt).After(ParseTime(items[j].Question.CreatedAt))
		})
		groups = append(groups, InvestigationGroup{Key: key, Label: investigationGroupLabel(key), Items: items})
	}
	return groups
}

// -------------------------------------------------------------- page shaping

type NoteView struct {
	Note    gochujang.Note
	Title   string
	Excerpt string
}

func noteViews(items []gochujang.Note) []NoteView {
	out := make([]NoteView, 0, len(items))
	for _, n := range items {
		excerpt := AfterFirstLine(n.Text)
		if excerpt != "" {
			excerpt = Truncate(excerpt, 420)
		}
		out = append(out, NoteView{Note: n, Title: entryFirstLine(n.Text), Excerpt: excerpt})
	}
	return out
}

type NextStepView struct {
	Text          string
	ModelAuthored bool
	EpisodeID     string
	EpisodeTitle  string
	Date          string
}

type ConclusionView struct {
	Text          string
	ModelAuthored bool
	ExperimentID  string
	Title         string
	Date          string
}

// LifecycleEventView is one append-only question event. The event record and
// transition are harness-recorded; note text is shown as recorded without
// inferring a resolution the canonical question status does not carry.
type LifecycleEventView struct {
	ID            string
	Event         string
	EventLabel    string
	FromStatus    string
	ToStatus      string
	HasTransition bool
	Note          string
	Evidence      json.RawMessage
	CreatedAt     string
}

// ConclusionEventView is a recorded conclusion event. The text is
// model-authored and retained even when a later event reopened the question.
type ConclusionEventView struct {
	ID        string
	Text      string
	ToStatus  string
	CreatedAt string
	Evidence  json.RawMessage
}

type InvestigationPage struct {
	Base
	Thread          gochujang.Thread
	Question        gochujang.Question
	Session         *gochujang.Session
	SessionEpisodes []gochujang.Episode
	LinkedEpisodes  []gochujang.Episode
	Notes           []NoteView
	Experiments     []ExperimentView
	Predictions     []PredictionView
	Revisions       []gochujang.Revision
	Calibration     bool
	Mock            bool
	StatusKey       string
	StatusLabel     string
	Counts          InvestigationCounts
	StatusNote      string
	NextStep        *NextStepView
	Conclusion      *ConclusionView
	Chart           template.HTML
	HasChart        bool
	OriginEmpty     bool

	// Schema v2 question lifecycle. The canonical question status above stays
	// authoritative; these views explain the recorded path to it.
	Timeline             []LifecycleEventView
	HasTimeline          bool
	LatestConclusion     *ConclusionEventView
	EarlierConclusions   []ConclusionEventView
	ConclusionStatusNote string
}

// lifecycleEvents merges the question lifecycle from the thread with the
// detail fields, keeping the API's append-only order and removing duplicate
// event IDs. Thread events win when both are present.
func lifecycleEvents(thread gochujang.Thread) []LifecycleEventView {
	events := thread.Events
	if len(events) == 0 {
		events = thread.Question.LifecycleEvents
	}
	if len(events) == 0 {
		events = thread.Question.StatusHistory
	}
	seen := map[string]bool{}
	out := make([]LifecycleEventView, 0, len(events))
	for _, e := range events {
		if e.ID != "" {
			if seen[e.ID] {
				continue
			}
			seen[e.ID] = true
		}
		view := LifecycleEventView{
			ID:         e.ID,
			Event:      e.Event,
			EventLabel: Humanize(strings.ReplaceAll(e.Event, "_", " ")),
			Note:       strings.TrimSpace(deref(e.Note)),
			Evidence:   e.Evidence,
			CreatedAt:  e.CreatedAt,
		}
		if view.EventLabel == "" {
			view.EventLabel = "status event"
		}
		if e.FromStatus != nil {
			view.FromStatus = investigationStatusLabel(*e.FromStatus)
		}
		if e.ToStatus != "" {
			view.ToStatus = investigationStatusLabel(e.ToStatus)
		}
		view.HasTransition = view.FromStatus != "" || view.ToStatus != ""
		out = append(out, view)
	}
	return out
}

// conclusionEvents returns recorded conclusion events newest-first, without
// inventing one from journal prose or an experiment conclusion.
func conclusionEvents(thread gochujang.Thread) []ConclusionEventView {
	events := thread.Conclusions
	if len(events) == 0 {
		events = thread.Question.Conclusions
	}
	if len(events) == 0 {
		if latest := firstConclusion(thread); latest != nil {
			events = []gochujang.QuestionEvent{*latest}
		}
	}
	seen := map[string]bool{}
	out := make([]ConclusionEventView, 0, len(events))
	for _, e := range events {
		if e.ID != "" {
			if seen[e.ID] {
				continue
			}
			seen[e.ID] = true
		}
		out = append(out, ConclusionEventView{
			ID:        e.ID,
			Text:      strings.TrimSpace(deref(e.Note)),
			ToStatus:  investigationStatusLabel(e.ToStatus),
			CreatedAt: e.CreatedAt,
			Evidence:  e.Evidence,
		})
	}
	// The API returns conclusions in append order; show the latest first while
	// retaining every earlier recorded conclusion.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func firstConclusion(thread gochujang.Thread) *gochujang.QuestionEvent {
	if thread.LatestConclusion != nil {
		return thread.LatestConclusion
	}
	return thread.Question.LatestConclusion
}

// conclusionStatusNote states the canonical status when a recorded conclusion
// exists that the question status does not reflect. It never resolves the
// question on the page's own authority.
func conclusionStatusNote(question gochujang.Question, latest *ConclusionEventView) string {
	if latest == nil {
		return ""
	}
	if investigationStatusKey(question.Status) == "concluded" || investigationStatusKey(question.Status) == "resolved" {
		return ""
	}
	return "The question record still says " + investigationStatusLabel(question.Status) + ". The conclusion above is retained as recorded; the status was not changed."
}

// episodesTaggedWith returns episodes that name the question in their tags.
// The link is an explicit recorded tag, not an inferred narrative.
func episodesTaggedWith(questionID string, episodes []gochujang.Episode) []gochujang.Episode {
	var out []gochujang.Episode
	// Tags seen in the record use a lower-case q- form of the question id.
	for _, e := range episodes {
		if HasTag(e.Tags, questionID) || HasTag(e.Tags, "q-"+questionID) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return ParseTime(out[i].CreatedAt).After(ParseTime(out[j].CreatedAt))
	})
	return out
}

func nextStepView(episodes []gochujang.Episode) *NextStepView {
	for _, e := range episodes {
		if e.CausalSummary == nil || strings.TrimSpace(*e.CausalSummary) == "" {
			continue
		}
		return &NextStepView{
			Text:          strings.TrimSpace(*e.CausalSummary),
			ModelAuthored: !HasTag(e.Tags, "harness-generated"),
			EpisodeID:     e.ID,
			EpisodeTitle:  e.Title,
			Date:          e.CreatedAt,
		}
	}
	return nil
}

func conclusionView(experiments []gochujang.Experiment) *ConclusionView {
	var latest *ConclusionView
	for _, e := range experiments {
		if e.Conclusion == nil || strings.TrimSpace(*e.Conclusion) == "" {
			continue
		}
		if latest != nil && !ParseTime(e.CreatedAt).After(ParseTime(latest.Date)) {
			continue
		}
		latest = &ConclusionView{
			Text:          strings.TrimSpace(*e.Conclusion),
			ModelAuthored: true,
			ExperimentID:  e.ID,
			Title:         e.Title,
			Date:          e.CreatedAt,
		}
	}
	return latest
}

func statusNote(question gochujang.Question, linked []gochujang.Episode) string {
	if investigationStatusKey(question.Status) != "open" || len(linked) == 0 {
		return ""
	}
	for _, e := range linked {
		if e.Outcome != nil && strings.TrimSpace(*e.Outcome) != "" {
			return "The question record still says open. An episode tagged with this question records an outcome; the question status has not been changed."
		}
	}
	return ""
}
