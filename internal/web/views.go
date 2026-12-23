package web

// Shared record views. The investigation dossier and the workshop describe the
// same experiments, runs and predictions; these builders are the single place
// that shapes those records, so neither page can leave a union half-populated.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

// ExperimentView is one frozen experiment as both the dossier and workshop
// need it: the record, its recorded conclusion, and any runs known to the page.
type ExperimentView struct {
	Experiment    gochujang.Experiment
	Conclusion    string
	HasConclusion bool
	Preregistered bool
	Runs          []RunView
}

type RunView struct {
	Run           gochujang.ExperimentRun
	ExperimentID  string
	ExperimentRef string
	ID            string
	Status        string
	ExitCode      string
	Seed          string
	Wall          string
	Metrics       json.RawMessage
}

type PredictionView struct {
	Prediction gochujang.Prediction
	Summary    string
	ID         string
	Target     string
	Expected   string
	Tolerance  string
	Resolution string
	Error      string
	Resolved   bool
	Heldout    bool

	// Resolution provenance recorded by the harness. These are labels and
	// links; the observatory never infers a resolution from prose.
	ResolvedByKind      string
	ResolvedByID        string
	ResolvedByHref      string
	ResolvedSessionID   string
	ResolvedSessionHref string
	ResolutionNote      string
	Preregistered       bool
	ExperimentIDs       []string
	TargetKey           string
}

// newExperimentView builds the one experiment view both editorial surfaces use.
func newExperimentView(e gochujang.Experiment, runs []gochujang.ExperimentRun) ExperimentView {
	conclusion, has := experimentConclusion(e)
	view := ExperimentView{
		Experiment:    e,
		Conclusion:    conclusion,
		HasConclusion: has,
		Preregistered: e.Preregistered || e.Prediction != nil,
		Runs:          newRunViews(runs, e.Title),
	}
	return view
}

func experimentConclusion(e gochujang.Experiment) (string, bool) {
	if e.Conclusion == nil {
		return "", false
	}
	s := strings.TrimSpace(*e.Conclusion)
	return s, s != ""
}

// newRunViews shapes runs newest-first with a stable experiment reference.
func newRunViews(items []gochujang.ExperimentRun, experimentRef string) []RunView {
	out := make([]RunView, 0, len(items))
	for _, r := range items {
		out = append(out, newRunView(r, experimentRef))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

func newRunView(r gochujang.ExperimentRun, experimentRef string) RunView {
	view := RunView{
		Run:           r,
		ExperimentID:  r.ExperimentID,
		ExperimentRef: experimentRef,
		ID:            r.ID,
		Status:        StatusLabel(r.Status),
		Metrics:       r.Metrics,
		ExitCode:      "—",
		Seed:          "—",
		Wall:          "—",
	}
	if r.ExitCode != nil {
		view.ExitCode = fmt.Sprint(*r.ExitCode)
	}
	if r.Seed != nil {
		view.Seed = fmt.Sprint(*r.Seed)
	}
	if r.WallTime != nil {
		view.Wall = fmt.Sprintf("%.3fs", *r.WallTime)
	}
	return view
}

func newPredictionViews(items []gochujang.Prediction) []PredictionView {
	out := make([]PredictionView, 0, len(items))
	for _, p := range items {
		out = append(out, newPredictionView(p))
	}
	return out
}

// newPredictionView uses only the recorded resolution fields. A predication
// remains unresolved unless the prediction row itself says resolved.
func newPredictionView(p gochujang.Prediction) PredictionView {
	view := PredictionView{
		Prediction:    p,
		Summary:       predictionSummary(p.Expected),
		ID:            p.ID,
		Target:        predictionTarget(p.Target),
		Expected:      predictionExpected(p.Expected),
		Resolved:      p.Resolved,
		Heldout:       p.IsHeldout,
		Preregistered: p.Preregistered || len(p.ExperimentIDs) > 0,
		ExperimentIDs: p.ExperimentIDs,
	}
	if p.Tolerance != nil {
		view.Tolerance = "±" + Num(*p.Tolerance)
	}
	if p.TargetKey != nil {
		view.TargetKey = strings.TrimSpace(*p.TargetKey)
	}
	view.Error = predictionError(p)
	if p.Resolved {
		view.Resolution = "resolved"
		if p.ResolvedAt != nil && strings.TrimSpace(*p.ResolvedAt) != "" {
			view.Resolution = "resolved " + DateShort(*p.ResolvedAt)
		}
		if p.ResolvedByKind != nil {
			view.ResolvedByKind = Humanize(strings.TrimSpace(*p.ResolvedByKind))
		}
		if p.ResolvedByID != nil {
			view.ResolvedByID = strings.TrimSpace(*p.ResolvedByID)
			view.ResolvedByHref = recordHref(deref(p.ResolvedByKind), view.ResolvedByID)
		}
		if p.ResolvedSessionID != nil && gochujang.ValidID(*p.ResolvedSessionID) {
			view.ResolvedSessionID = *p.ResolvedSessionID
			view.ResolvedSessionHref = "/sessions/" + *p.ResolvedSessionID
		}
		if p.ResolutionNote != nil {
			view.ResolutionNote = strings.TrimSpace(*p.ResolutionNote)
		}
	} else {
		view.Resolution = "unresolved"
	}
	return view
}

// recordHref links only record kinds with a permanent page and a valid id.
func recordHref(kind, id string) string {
	if !gochujang.ValidID(id) {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "observation":
		return "/observations/" + id
	case "experiment":
		return "/laboratory/experiments/" + id
	case "artifact":
		return "/laboratory/artifacts/" + id
	default:
		return ""
	}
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

func predictionError(p gochujang.Prediction) string {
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
