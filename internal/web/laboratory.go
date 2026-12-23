package web

import (
	"encoding/json"
	"net/http"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
	"golang.org/x/sync/errgroup"
)

// ------------------------------------------------------------------- laboratory

type AdHocRun struct {
	Step    gochujang.Step
	Session *gochujang.Session
	Detail  gochujang.StepDetail
}

type LaboratoryPage struct {
	Base
	Featured    *ExperimentView
	Experiments []ExperimentView
	Runs        []RunView
	Artifacts   []gochujang.Artifact
	Predictions []PredictionView
	AdHoc       []AdHocRun
	// Empty reports that no research-scope workshop records remain after
	// mock and calibration/synthetic sessions are filtered out.
	Empty bool
	// HasArchived reports that at least one workshop record was withheld
	// because its session is mock or calibration/synthetic.
	HasArchived bool
}

type ExperimentPage struct {
	Base
	Experiment    gochujang.Experiment
	Conclusion    string
	Preregistered bool
	Result        ExperimentResultView
	Runs          []RunView
	Artifacts     []gochujang.Artifact
}

type ArtifactPage struct {
	Base
	View ArtifactView
}

func (s *Server) laboratory(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		experiments []gochujang.Experiment
		runs        []gochujang.ExperimentRun
		artifacts   []gochujang.Artifact
		predictions []gochujang.Prediction
		adHocSteps  []gochujang.Step
		meta        cache.Meta
	)
	// Fetch the whole workshop ledger, including mock rows, then apply the
	// research scope below from the session provenance. Asking the API for the
	// full set keeps the workshop honest about what moved to the Archive, and
	// it still works against an API that does not scope reads itself.
	includeMock := true
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		v, m, err := s.loadExperiments(gctx, gochujang.ExperimentQuery{ListOptions: gochujang.ListOptions{Limit: 100}, IncludeMock: &includeMock})
		if err == nil {
			experiments, meta = v.Items, pick(meta, m)
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadRuns(gctx, gochujang.RunQuery{ListOptions: gochujang.ListOptions{Limit: 100}, IncludeMock: &includeMock})
		if err == nil {
			runs = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadArtifacts(gctx, gochujang.ArtifactQuery{ListOptions: gochujang.ListOptions{Limit: 100}, IncludeMock: &includeMock})
		if err == nil {
			artifacts = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadPredictions(gctx, gochujang.PredictionQuery{ListOptions: gochujang.ListOptions{Limit: 100}, IncludeMock: &includeMock})
		if err == nil {
			predictions = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadActivity(gctx, gochujang.ActivityQuery{Kind: "python_run", ListOptions: gochujang.ListOptions{Limit: 50}, IncludeMock: &includeMock})
		if err == nil {
			adHocSteps = v.Items
		}
		return nil
	})
	_ = g.Wait()

	sessions := s.sessionMap(ctx)

	// The workshop is a research view. Mock and calibration/synthetic sessions
	// are plumbing or instrument tests, so their experiments, runs, artifacts,
	// predictions and ad hoc executions belong to the Archive instead.
	allExperiments := experiments
	allRuns, allArtifacts, allPredictions, allAdHocSteps := runs, artifacts, predictions, adHocSteps
	experiments = filterWorkshopExperiments(experiments, sessions)
	runs = filterWorkshopRuns(runs, allExperiments, sessions)
	artifacts = filterWorkshopArtifacts(artifacts, sessions)
	predictions = filterWorkshopPredictions(predictions, sessions)
	adHocSteps = filterWorkshopSteps(adHocSteps, sessions)
	hasArchived := len(allExperiments) > len(experiments) ||
		len(allRuns) > len(runs) ||
		len(allArtifacts) > len(artifacts) ||
		len(allPredictions) > len(predictions) ||
		len(allAdHocSteps) > len(adHocSteps)

	adhoc := make([]AdHocRun, 0, len(adHocSteps))
	for _, st := range adHocSteps {
		detail, _, err := s.loadStep(ctx, st.ID)
		if err != nil {
			continue
		}
		var sess *gochujang.Session
		if v, ok := sessions[st.SessionID]; ok {
			sess = &v
		}
		adhoc = append(adhoc, AdHocRun{Step: detail, Session: sess, Detail: gochujang.ParseStepDetail(detail)})
	}

	titles := make(map[string]string, len(experiments))
	runsByExperiment := make(map[string][]gochujang.ExperimentRun, len(experiments))
	for _, e := range experiments {
		titles[e.ID] = e.Title
	}
	for _, run := range runs {
		runsByExperiment[run.ExperimentID] = append(runsByExperiment[run.ExperimentID], run)
	}
	experimentViews := make([]ExperimentView, 0, len(experiments))
	for _, e := range experiments {
		experimentViews = append(experimentViews, newExperimentView(e, runsByExperiment[e.ID]))
	}
	runViews := make([]RunView, 0, len(runs))
	for _, run := range runs {
		runViews = append(runViews, newRunView(run, titles[run.ExperimentID]))
	}
	predictionViews := newPredictionViews(predictions)
	var featured *ExperimentView
	if e := featuredExperiment(experiments); e != nil {
		view := newExperimentView(*e, runsByExperiment[e.ID])
		featured = &view
	}

	base := s.base(r, "/laboratory", "Workshop — gochujang.", "Frozen experiments, pre-registered predictions and the artifacts research sessions produce.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "laboratory", LaboratoryPage{
		Base:        base,
		Featured:    featured,
		Experiments: experimentViews,
		Runs:        runViews,
		Artifacts:   artifacts,
		Predictions: predictionViews,
		AdHoc:       adhoc,
		Empty: len(experimentViews) == 0 && len(runViews) == 0 &&
			len(predictionViews) == 0 && len(artifacts) == 0 && len(adhoc) == 0,
		HasArchived: hasArchived,
	})
}

func (s *Server) experiment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochujang.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	exp, meta, err := s.loadExperiment(ctx, id)
	if err != nil {
		if gochujang.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The experiment could not be loaded.")
		return
	}
	includeMock := true
	runs, _, _ := s.loadRuns(ctx, gochujang.RunQuery{ExperimentID: id, ListOptions: gochujang.ListOptions{Limit: 100}, IncludeMock: &includeMock})
	var artifacts []gochujang.Artifact
	if exp.SessionID != nil {
		if v, _, err := s.loadArtifacts(ctx, gochujang.ArtifactQuery{SessionID: *exp.SessionID, ListOptions: gochujang.ListOptions{Limit: 500}, IncludeMock: &includeMock}); err == nil {
			for _, a := range v.Items {
				var m struct {
					ExperimentID string `json:"experiment_id"`
				}
				_ = json.Unmarshal(a.Manifest, &m)
				if m.ExperimentID == id {
					artifacts = append(artifacts, a)
				}
			}
		}
	}
	view := newExperimentView(exp, runs.Items)
	base := s.base(r, "/laboratory/experiments/"+id, exp.Title+" — gochujang.", truncatePlain(exp.Title, 155))
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "experiment", ExperimentPage{
		Base:          base,
		Experiment:    exp,
		Conclusion:    view.Conclusion,
		Preregistered: view.Preregistered,
		Result:        experimentResultView(exp.Result),
		Runs:          view.Runs,
		Artifacts:     artifacts,
	})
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
	base := s.base(r, "/laboratory/artifacts/"+id, a.Name+" — gochujang.", view.Summary+" registered in Gochu's workshop.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "artifact", ArtifactPage{Base: base, View: view})
}

// workshopSessionInScope reports whether a record attached to sessionID belongs
// to the default research scope. Mock and calibration/synthetic sessions are
// plumbing or instrument tests; they are kept in the Archive instead. A record
// with no session, or a session absent from the loaded ledger, carries no
// mock/calibration evidence and stays in scope, matching the API's
// research-session predicate.
func workshopSessionInScope(sessionID *string, sessions map[string]gochujang.Session) bool {
	if sessionID == nil {
		return true
	}
	session, ok := sessions[*sessionID]
	if !ok {
		return true
	}
	return !archivalSession(session.Provenance)
}

func filterWorkshopExperiments(items []gochujang.Experiment, sessions map[string]gochujang.Session) []gochujang.Experiment {
	out := make([]gochujang.Experiment, 0, len(items))
	for _, e := range items {
		if workshopSessionInScope(e.SessionID, sessions) {
			out = append(out, e)
		}
	}
	return out
}

func filterWorkshopArtifacts(items []gochujang.Artifact, sessions map[string]gochujang.Session) []gochujang.Artifact {
	out := make([]gochujang.Artifact, 0, len(items))
	for _, a := range items {
		if workshopSessionInScope(a.SessionID, sessions) {
			out = append(out, a)
		}
	}
	return out
}

func filterWorkshopSteps(items []gochujang.Step, sessions map[string]gochujang.Session) []gochujang.Step {
	out := make([]gochujang.Step, 0, len(items))
	for _, st := range items {
		sessionID := st.SessionID
		if workshopSessionInScope(&sessionID, sessions) {
			out = append(out, st)
		}
	}
	return out
}

func filterWorkshopPredictions(items []gochujang.Prediction, sessions map[string]gochujang.Session) []gochujang.Prediction {
	out := make([]gochujang.Prediction, 0, len(items))
	for _, p := range items {
		if workshopSessionInScope(p.SessionID, sessions) {
			out = append(out, p)
		}
	}
	return out
}

// filterWorkshopRuns drops runs whose own session or whose experiment belongs
// to a mock or calibration/synthetic session. Older run rows have no session
// id, so the experiment's session is the authoritative provenance.
func filterWorkshopRuns(items []gochujang.ExperimentRun, experiments []gochujang.Experiment, sessions map[string]gochujang.Session) []gochujang.ExperimentRun {
	archived := make(map[string]bool, len(experiments))
	for _, e := range experiments {
		if !workshopSessionInScope(e.SessionID, sessions) {
			archived[e.ID] = true
		}
	}
	out := make([]gochujang.ExperimentRun, 0, len(items))
	for _, run := range items {
		if archived[run.ExperimentID] || !workshopSessionInScope(run.SessionID, sessions) {
			continue
		}
		out = append(out, run)
	}
	return out
}
