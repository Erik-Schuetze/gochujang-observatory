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
	Experiments   []gochu.Experiment
	Runs          []gochu.ExperimentRun
	Artifacts     []gochu.Artifact
	Predictions   []gochu.Prediction
	AdHoc         []AdHocRun
	OpenQuestion  *gochu.Question
	NextStep      string
	NextStepModel bool
}

type ExperimentPage struct {
	Base
	Experiment gochu.Experiment
	Runs       []gochu.ExperimentRun
	Artifacts  []gochu.Artifact
}

type ArtifactPage struct {
	Base
	Artifact gochu.Artifact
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
		current     gochu.Current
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
	g.Go(func() error {
		v, m, err := s.loadCurrent(gctx)
		if err == nil {
			current, meta = v, pick(meta, m)
		}
		return nil
	})
	_ = g.Wait()

	adhoc := make([]AdHocRun, 0, len(adHocSteps))
	for _, st := range adHocSteps {
		detail, _, err := s.loadStep(ctx, st.ID)
		if err != nil {
			continue
		}
		var sess *gochu.Session
		if v, ok := s.sessionMap(ctx)[st.SessionID]; ok {
			sess = &v
		}
		adhoc = append(adhoc, AdHocRun{Step: detail, Session: sess, Detail: gochu.ParseStepDetail(detail)})
	}

	nextStep := ""
	nextModel := false
	if current.LatestEpisode != nil && current.LatestEpisode.CausalSummary != nil {
		nextStep = *current.LatestEpisode.CausalSummary
		nextModel = !HasTag(current.LatestEpisode.Tags, "harness-generated")
	}

	base := s.base(r, "/laboratory", "Laboratory — gochu.", "Gochu's frozen experiments, ad hoc tool runs, artifacts and pre-registered predictions.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "laboratory", LaboratoryPage{
		Base:          base,
		Experiments:   experiments,
		Runs:          runs,
		Artifacts:     artifacts,
		Predictions:   predictions,
		AdHoc:         adhoc,
		OpenQuestion:  current.ActiveQuestion,
		NextStep:      nextStep,
		NextStepModel: nextModel,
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
	runs, _, _ := s.loadRuns(ctx, gochu.RunQuery{ExperimentID: id, ListOptions: gochu.ListOptions{Limit: 100}})
	var artifacts []gochu.Artifact
	if exp.SessionID != nil {
		if v, _, err := s.loadArtifacts(ctx, gochu.ArtifactQuery{SessionID: *exp.SessionID, ListOptions: gochu.ListOptions{Limit: 500}}); err == nil {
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
	base := s.base(r, "/laboratory/experiments/"+id, exp.Title+" — gochu.", truncatePlain(exp.Title, 155))
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "experiment", ExperimentPage{Base: base, Experiment: exp, Runs: runs.Items, Artifacts: artifacts})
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
	base := s.base(r, "/laboratory/artifacts/"+id, a.Name+" — gochu.", "A registered Gochu artifact.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "artifact", ArtifactPage{Base: base, Artifact: a})
}
