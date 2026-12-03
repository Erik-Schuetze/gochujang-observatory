package web

// Investigation dossier shaping. The list and the detail page derive their
// counts from thread data so a cited-observation count cannot drift between
// the two surfaces.

import (
	"encoding/json"
	"fmt"
	"html/template"
	"sort"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochu"
)

type InvestigationCounts struct {
	Origins     int
	Theories    int
	Predictions int
	Experiments int
	Revisions   int
	Children    int
}

func countsFromThread(t gochu.Thread) InvestigationCounts {
	return InvestigationCounts{
		Origins:     len(t.OriginObservations),
		Theories:    len(t.Theories),
		Predictions: len(t.Predictions),
		Experiments: len(t.Experiments),
		Revisions:   len(t.Revisions),
		Children:    len(t.Children),
	}
}

func countsFromSummary(t gochu.ThreadSummary) InvestigationCounts {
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
	Question    gochu.Question
	Session     *gochu.Session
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

func itemFromThread(t gochu.Thread, sessions map[string]gochu.Session) InvestigationItem {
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

func itemFromSummary(t gochu.ThreadSummary, sessions map[string]gochu.Session) InvestigationItem {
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

// ---------------------------------------------------------------- predictions

type PredictionView struct {
	ID         string
	Target     string
	Expected   string
	Tolerance  string
	Resolution string
	Error      string
	Resolved   bool
	Heldout    bool
}

func predictionViews(items []gochu.Prediction) []PredictionView {
	out := make([]PredictionView, 0, len(items))
	for _, p := range items {
		view := PredictionView{
			ID:       p.ID,
			Target:   predictionTarget(p.Target),
			Expected: predictionExpected(p.Expected),
			Resolved: p.Resolved,
			Heldout:  p.IsHeldout,
		}
		if p.Tolerance != nil {
			view.Tolerance = "±" + Num(*p.Tolerance)
		}
		if p.Resolved {
			view.Resolution = "resolved"
			if p.ResolvedAt != nil {
				view.Resolution = "resolved " + DateShort(*p.ResolvedAt)
			}
		} else {
			view.Resolution = "unresolved"
		}
		view.Error = predictionError(p)
		out = append(out, view)
	}
	return out
}

func predictionTarget(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return "—"
	}
	var t struct {
		Kind    string             `json:"kind"`
		World   string             `json:"world"`
		Action  string             `json:"action"`
		Feature string             `json:"feature"`
		Params  map[string]float64 `json:"params"`
	}
	if err := json.Unmarshal(raw, &t); err != nil {
		return "—"
	}
	parts := make([]string, 0, 4)
	if t.World != "" {
		parts = append(parts, WorldLabel(t.World))
	}
	if t.Action != "" {
		parts = append(parts, t.Action)
	}
	if t.Feature != "" {
		parts = append(parts, t.Feature)
	}
	if len(t.Params) > 0 {
		keys := make([]string, 0, len(t.Params))
		for k := range t.Params {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		pairs := make([]string, 0, len(keys))
		for _, k := range keys {
			pairs = append(pairs, k+"="+Num(t.Params[k]))
		}
		parts = append(parts, "("+strings.Join(pairs, ", ")+")")
	}
	if len(parts) == 0 {
		return "—"
	}
	return strings.Join(parts, " · ")
}

func predictionExpected(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return "—"
	}
	var e struct {
		Kind  string          `json:"kind"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		return "—"
	}
	value := formatJSONValue(e.Value)
	if e.Kind == "" {
		return value
	}
	return e.Kind + " " + value
}

func predictionError(p gochu.Prediction) string {
	parts := make([]string, 0, 2)
	if p.ErrorKind != nil && *p.ErrorKind != "" {
		parts = append(parts, Humanize(*p.ErrorKind))
	}
	if p.ErrorValue != nil {
		parts = append(parts, Num(*p.ErrorValue))
	}
	if p.Brier != nil {
		parts = append(parts, "Brier "+Num(*p.Brier))
	}
	if len(parts) == 0 {
		return "—"
	}
	return strings.Join(parts, " ")
}

func formatJSONValue(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return "—"
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	switch x := v.(type) {
	case float64:
		return Num(x)
	case string:
		return x
	case bool:
		return fmt.Sprint(x)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		return string(b)
	}
}

// --------------------------------------------------------------- experiments

type RunView struct {
	ID       string
	Status   string
	ExitCode string
	Seed     string
	Wall     string
	Metrics  json.RawMessage
}

type ExperimentView struct {
	Experiment gochu.Experiment
	Runs       []RunView
}

func runViews(items []gochu.ExperimentRun) []RunView {
	out := make([]RunView, 0, len(items))
	for _, r := range items {
		view := RunView{ID: r.ID, Status: StatusLabel(r.Status), Metrics: r.Metrics}
		if r.ExitCode != nil {
			view.ExitCode = fmt.Sprint(*r.ExitCode)
		} else {
			view.ExitCode = "—"
		}
		if r.Seed != nil {
			view.Seed = fmt.Sprint(*r.Seed)
		} else {
			view.Seed = "—"
		}
		if r.WallTime != nil {
			view.Wall = fmt.Sprintf("%.3fs", *r.WallTime)
		} else {
			view.Wall = "—"
		}
		out = append(out, view)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

// -------------------------------------------------------------- page shaping

type NoteView struct {
	Note    gochu.Note
	Title   string
	Excerpt string
}

func noteViews(items []gochu.Note) []NoteView {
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

type InvestigationPage struct {
	Base
	Thread          gochu.Thread
	Question        gochu.Question
	Session         *gochu.Session
	SessionEpisodes []gochu.Episode
	LinkedEpisodes  []gochu.Episode
	Notes           []NoteView
	Experiments     []ExperimentView
	Predictions     []PredictionView
	Revisions       []gochu.Revision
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
}

// episodesTaggedWith returns episodes that name the question in their tags.
// The link is an explicit recorded tag, not an inferred narrative.
func episodesTaggedWith(questionID string, episodes []gochu.Episode) []gochu.Episode {
	var out []gochu.Episode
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

func nextStepView(episodes []gochu.Episode) *NextStepView {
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

func conclusionView(experiments []gochu.Experiment) *ConclusionView {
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

func statusNote(question gochu.Question, linked []gochu.Episode) string {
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
