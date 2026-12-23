package web

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

var (
	specCurrent = cache.Spec{TTL: 0, MaxStale: time.Hour}
	specHealth  = cache.Spec{TTL: 0, MaxStale: time.Hour}
	specStatus  = cache.Spec{TTL: 5 * time.Second, MaxStale: time.Hour}
	specMetrics = cache.Spec{TTL: 15 * time.Second, MaxStale: time.Hour}
	specList    = cache.Spec{TTL: 20 * time.Second, MaxStale: 24 * time.Hour}
	specItem    = cache.Spec{TTL: 60 * time.Second, MaxStale: 24 * time.Hour}
	specLong    = cache.Spec{TTL: 5 * time.Minute, MaxStale: 24 * time.Hour}
	specNoCache = cache.Spec{TTL: 0, MaxStale: time.Nanosecond}
	specSync    = cache.Spec{TTL: 15 * time.Second, MaxStale: 24 * time.Hour}
)

// loadSync fetches the additive replication metadata. A live-mode API that does
// not serve /v1/sync (404/405) is not an error; it simply yields nil.
func (s *Server) loadSync(ctx context.Context) (*gochujang.Sync, cache.Meta, error) {
	v, meta, err := cache.Fetch(ctx, s.store, "sync", specSync, func(ctx context.Context) (gochujang.Sync, string, error) {
		sync, err := s.client.Sync(ctx)
		if err != nil {
			var apiErr *gochujang.APIError
			if errors.As(err, &apiErr) && (apiErr.Status == 404 || apiErr.Status == 405) {
				return gochujang.Sync{}, "", nil
			}
			return gochujang.Sync{}, "", err
		}
		return sync, "", nil
	})
	if err != nil {
		return nil, meta, err
	}
	if !strings.EqualFold(v.Mode, "replica") {
		return nil, meta, nil
	}
	return &v, meta, nil
}

// freshness combines fetch freshness with replica metadata when available.
func (s *Server) freshness(ctx context.Context, meta cache.Meta) FreshnessView {
	sync, _, _ := s.loadSync(ctx)
	return FreshnessWith(meta, sync)
}

func listKey(resource string, q url.Values) string {
	if len(q) == 0 {
		return resource
	}
	return resource + "?" + q.Encode()
}

func itemKey(resource, id string) string {
	return resource + "/" + id
}

func (s *Server) loadCurrent(ctx context.Context) (gochujang.Current, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, "current", specCurrent, func(ctx context.Context) (gochujang.Current, string, error) {
		v, err := s.client.Current(ctx)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadHealth(ctx context.Context) (gochujang.Health, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, "health", specHealth, func(ctx context.Context) (gochujang.Health, string, error) {
		v, err := s.client.Health(ctx)
		var ue *gochujang.UnavailableError
		if errors.As(err, &ue) {
			// A 503 health response is still a complete health record. Keep it
			// so the Status page can distinguish "database unavailable" from
			// "API unreachable"; the page checks database.available.
			return v, v.GeneratedAt, nil
		}
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadStatus(ctx context.Context) (gochujang.StatusEnvelope, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, "status", specStatus, func(ctx context.Context) (gochujang.StatusEnvelope, string, error) {
		v, err := s.client.Status(ctx)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadMetrics(ctx context.Context) (gochujang.Metrics, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, "metrics", specMetrics, func(ctx context.Context) (gochujang.Metrics, string, error) {
		v, err := s.client.Metrics(ctx)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadCapabilities(ctx context.Context) (gochujang.Capabilities, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, "capabilities", specLong, func(ctx context.Context) (gochujang.Capabilities, string, error) {
		v, err := s.client.Capabilities(ctx)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadSessions(ctx context.Context, q gochujang.SessionQuery) (gochujang.Page[gochujang.Session], cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("sessions", q.Values()), specList, func(ctx context.Context) (gochujang.Page[gochujang.Session], string, error) {
		v, err := s.client.Sessions(ctx, q)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadSession(ctx context.Context, id string) (gochujang.Session, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, itemKey("sessions", id), specItem, func(ctx context.Context) (gochujang.Session, string, error) {
		v, err := s.client.Session(ctx, id)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadActivity(ctx context.Context, q gochujang.ActivityQuery) (gochujang.Page[gochujang.Step], cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("activity", q.Values()), specList, func(ctx context.Context) (gochujang.Page[gochujang.Step], string, error) {
		v, err := s.client.Activity(ctx, q)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadStep(ctx context.Context, id int64) (gochujang.Step, cache.Meta, error) {
	key := fmt.Sprintf("steps/%d", id)
	return cache.Fetch(ctx, s.store, key, specLong, func(ctx context.Context) (gochujang.Step, string, error) {
		v, err := s.client.Step(ctx, id)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadObservations(ctx context.Context, q gochujang.ObservationQuery) (gochujang.Page[gochujang.Observation], cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("observations", q.Values()), specList, func(ctx context.Context) (gochujang.Page[gochujang.Observation], string, error) {
		v, err := s.client.Observations(ctx, q)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadObservation(ctx context.Context, id string) (gochujang.Observation, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, itemKey("observations", id), specItem, func(ctx context.Context) (gochujang.Observation, string, error) {
		v, err := s.client.Observation(ctx, id)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadSources(ctx context.Context, q gochujang.SourceQuery) (gochujang.SourceBreakdown, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("sources", q.Values()), specList, func(ctx context.Context) (gochujang.SourceBreakdown, string, error) {
		v, err := s.client.Sources(ctx, q)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadQuestions(ctx context.Context, q gochujang.QuestionQuery) (gochujang.Page[gochujang.Question], cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("questions", q.Values()), specList, func(ctx context.Context) (gochujang.Page[gochujang.Question], string, error) {
		v, err := s.client.Questions(ctx, q)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadQuestion(ctx context.Context, id string) (gochujang.Question, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, itemKey("questions", id), specItem, func(ctx context.Context) (gochujang.Question, string, error) {
		v, err := s.client.Question(ctx, id)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadThread(ctx context.Context, id string) (gochujang.Thread, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, itemKey("threads", id), specList, func(ctx context.Context) (gochujang.Thread, string, error) {
		v, err := s.client.Thread(ctx, id)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadThreads(ctx context.Context, o gochujang.ListOptions) (gochujang.Page[gochujang.ThreadSummary], cache.Meta, error) {
	q := url.Values{}
	if o.Limit > 0 {
		q.Set("limit", fmt.Sprint(o.Limit))
	}
	if o.Offset > 0 {
		q.Set("offset", fmt.Sprint(o.Offset))
	}
	return cache.Fetch(ctx, s.store, listKey("threads", q), specList, func(ctx context.Context) (gochujang.Page[gochujang.ThreadSummary], string, error) {
		v, err := s.client.Threads(ctx, o)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadTheories(ctx context.Context, q gochujang.TheoryQuery) (gochujang.Page[gochujang.Theory], cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("theories", q.Values()), specList, func(ctx context.Context) (gochujang.Page[gochujang.Theory], string, error) {
		v, err := s.client.Theories(ctx, q)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadTheory(ctx context.Context, id string) (gochujang.Theory, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, itemKey("theories", id), specItem, func(ctx context.Context) (gochujang.Theory, string, error) {
		v, err := s.client.Theory(ctx, id)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadPredictions(ctx context.Context, q gochujang.PredictionQuery) (gochujang.Page[gochujang.Prediction], cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("predictions", q.Values()), specList, func(ctx context.Context) (gochujang.Page[gochujang.Prediction], string, error) {
		v, err := s.client.Predictions(ctx, q)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadRevisions(ctx context.Context, q gochujang.RevisionQuery) (gochujang.Page[gochujang.Revision], cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("revisions", q.Values()), specList, func(ctx context.Context) (gochujang.Page[gochujang.Revision], string, error) {
		v, err := s.client.Revisions(ctx, q)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadSurprises(ctx context.Context, q gochujang.SurpriseQuery) (gochujang.Page[gochujang.Surprise], cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("surprises", q.Values()), specList, func(ctx context.Context) (gochujang.Page[gochujang.Surprise], string, error) {
		v, err := s.client.Surprises(ctx, q)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadExperiments(ctx context.Context, q gochujang.ExperimentQuery) (gochujang.Page[gochujang.Experiment], cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("experiments", q.Values()), specList, func(ctx context.Context) (gochujang.Page[gochujang.Experiment], string, error) {
		v, err := s.client.Experiments(ctx, q)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadExperiment(ctx context.Context, id string) (gochujang.Experiment, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, itemKey("experiments", id), specItem, func(ctx context.Context) (gochujang.Experiment, string, error) {
		v, err := s.client.Experiment(ctx, id)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadRuns(ctx context.Context, q gochujang.RunQuery) (gochujang.Page[gochujang.ExperimentRun], cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("experiment-runs", q.Values()), specList, func(ctx context.Context) (gochujang.Page[gochujang.ExperimentRun], string, error) {
		v, err := s.client.ExperimentRuns(ctx, q)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadEpisodes(ctx context.Context, q gochujang.EpisodeQuery) (gochujang.Page[gochujang.Episode], cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("episodes", q.Values()), specList, func(ctx context.Context) (gochujang.Page[gochujang.Episode], string, error) {
		v, err := s.client.Episodes(ctx, q)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadEpisode(ctx context.Context, id string) (gochujang.Episode, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, itemKey("episodes", id), specItem, func(ctx context.Context) (gochujang.Episode, string, error) {
		v, err := s.client.Episode(ctx, id)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadNotes(ctx context.Context, q gochujang.NoteQuery) (gochujang.Page[gochujang.Note], cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("notes", q.Values()), specList, func(ctx context.Context) (gochujang.Page[gochujang.Note], string, error) {
		v, err := s.client.Notes(ctx, q)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadNote(ctx context.Context, id string) (gochujang.Note, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, itemKey("notes", id), specItem, func(ctx context.Context) (gochujang.Note, string, error) {
		v, err := s.client.Note(ctx, id)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadArtifacts(ctx context.Context, q gochujang.ArtifactQuery) (gochujang.Page[gochujang.Artifact], cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("artifacts", q.Values()), specList, func(ctx context.Context) (gochujang.Page[gochujang.Artifact], string, error) {
		v, err := s.client.Artifacts(ctx, q)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadArtifact(ctx context.Context, id string) (gochujang.Artifact, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, itemKey("artifacts", id), specItem, func(ctx context.Context) (gochujang.Artifact, string, error) {
		v, err := s.client.Artifact(ctx, id)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadMemory(ctx context.Context) (gochujang.Memory, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, "memory", specItem, func(ctx context.Context) (gochujang.Memory, string, error) {
		v, err := s.client.Memory(ctx)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadMemorySearch(ctx context.Context, query string, kinds []string, limit int) (gochujang.MemorySearch, cache.Meta, error) {
	key := fmt.Sprintf("memory/search?q=%s&kinds=%s&limit=%d", url.QueryEscape(query), url.QueryEscape(fmt.Sprint(kinds)), limit)
	return cache.Fetch(ctx, s.store, key, specNoCache, func(ctx context.Context) (gochujang.MemorySearch, string, error) {
		v, err := s.client.MemorySearch(ctx, query, kinds, limit)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadSkills(ctx context.Context) (gochujang.Skills, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, "skills", specItem, func(ctx context.Context) (gochujang.Skills, string, error) {
		v, err := s.client.Skills(ctx)
		return v, "", err
	})
}

func (s *Server) loadSelfModel(ctx context.Context) (gochujang.SelfModel, cache.Meta, error) {
	return cache.Fetch(ctx, s.store, "self-model", specLong, func(ctx context.Context) (gochujang.SelfModel, string, error) {
		v, err := s.client.SelfModel(ctx)
		return v, v.GeneratedAt, err
	})
}

func (s *Server) loadRetrieval(ctx context.Context, q gochujang.RetrievalQuery) (gochujang.Page[gochujang.RetrievalEntry], cache.Meta, error) {
	return cache.Fetch(ctx, s.store, listKey("retrieval-log", q.Values()), specItem, func(ctx context.Context) (gochujang.Page[gochujang.RetrievalEntry], string, error) {
		v, err := s.client.RetrievalLog(ctx, q)
		return v, v.GeneratedAt, err
	})
}
