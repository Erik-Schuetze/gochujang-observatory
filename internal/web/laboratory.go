package web

import (
	"encoding/json"
	"net/http"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochu"
	"golang.org/x/sync/errgroup"
)

// ------------------------------------------------------------------- laboratory

type AdHocRun struct {
	Step    gochu.Step
	Session *gochu.Session
	Detail  gochu.StepDetail
}

type LaboratoryPage struct {
	Base
	Featured    *ExperimentView
	Experiments []ExperimentView
	Runs        []RunView
	Artifacts   []gochu.Artifact
	Predictions []PredictionView
	AdHoc       []AdHocRun
}

type ExperimentPage struct {
	Base
	Experiment    gochu.Experiment
	Conclusion    string
	Preregistered bool
	Result        ExperimentResultView
	Runs          []RunView
	Artifacts     []gochu.Artifact
}

type ArtifactPage struct {
	Base
	View ArtifactView
}

func (s *Server) laboratory(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	var (
		experiments []gochu.Experiment
		runs        []gochu.ExperimentRun
		artifacts   []gochu.Artifact
		predictions []gochu.Prediction
		adHocSteps  []gochu.Step
		meta        cache.Meta
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		v, m, err := s.loadExperiments(gctx, gochu.ExperimentQuery{ListOptions: gochu.ListOptions{Limit: 100}})
		if err == nil {
			experiments, meta = v.Items, pick(meta, m)
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadRuns(gctx, gochu.RunQuery{ListOptions: gochu.ListOptions{Limit: 100}})
		if err == nil {
			runs = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadArtifacts(gctx, gochu.ArtifactQuery{ListOptions: gochu.ListOptions{Limit: 100}})
		if err == nil {
			artifacts = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadPredictions(gctx, gochu.PredictionQuery{ListOptions: gochu.ListOptions{Limit: 100}})
		if err == nil {
			predictions = v.Items
		}
		return nil
	})
	g.Go(func() error {
		v, _, err := s.loadActivity(gctx, gochu.ActivityQuery{Kind: "python_run", ListOptions: gochu.ListOptions{Limit: 50}})
		if err == nil {
			adHocSteps = v.Items
		}
		return nil
	})
	_ = g.Wait()

	sessions := s.sessionMap(ctx)
	adhoc := make([]AdHocRun, 0, len(adHocSteps))
	for _, st := range adHocSteps {
		detail, _, err := s.loadStep(ctx, st.ID)
		if err != nil {
			continue
		}
		var sess *gochu.Session
		if v, ok := sessions[st.SessionID]; ok {
			sess = &v
		}
		adhoc = append(adhoc, AdHocRun{Step: detail, Session: sess, Detail: gochu.ParseStepDetail(detail)})
	}

	titles := make(map[string]string, len(experiments))
	runsByExperiment := make(map[string][]gochu.ExperimentRun, len(experiments))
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

	base := s.base(r, "/laboratory", "Workshop — gochu.", "Frozen experiments, pre-registered predictions and the artifacts they produce.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "laboratory", LaboratoryPage{
		Base:        base,
		Featured:    featured,
		Experiments: experimentViews,
		Runs:        runViews,
		Artifacts:   artifacts,
		Predictions: predictionViews,
		AdHoc:       adhoc,
	})
}

func (s *Server) experiment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !gochu.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	exp, meta, err := s.loadExperiment(ctx, id)
	if err != nil {
		if gochu.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The experiment could not be loaded.")
		return
	}
	includeMock := true
	runs, _, _ := s.loadRuns(ctx, gochu.RunQuery{ExperimentID: id, ListOptions: gochu.ListOptions{Limit: 100}, IncludeMock: &includeMock})
	var artifacts []gochu.Artifact
	if exp.SessionID != nil {
		if v, _, err := s.loadArtifacts(ctx, gochu.ArtifactQuery{SessionID: *exp.SessionID, ListOptions: gochu.ListOptions{Limit: 500}, IncludeMock: &includeMock}); err == nil {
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
	base := s.base(r, "/laboratory/experiments/"+id, exp.Title+" — gochu.", truncatePlain(exp.Title, 155))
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
	if !gochu.ValidID(id) {
		s.notFound(w, r)
		return
	}
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	a, meta, err := s.loadArtifact(ctx, id)
	if err != nil {
		if gochu.IsNotFound(err) {
			s.notFound(w, r)
			return
		}
		s.renderError(w, r, http.StatusBadGateway, "The artifact could not be loaded.")
		return
	}
	view := s.artifactView(ctx, a)
	base := s.base(r, "/laboratory/artifacts/"+id, a.Name+" — gochu.", view.Summary+" registered in Gochu's workshop.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "artifact", ArtifactPage{Base: base, View: view})
}
