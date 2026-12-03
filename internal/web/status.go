package web

import (
	"net/http"
	"time"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochu"
)

// -------------------------------------------------------------------- self-model

type SelfModelPage struct {
	Base
	Self    gochu.SelfModel
	Metrics *gochu.Metrics
}

func (s *Server) selfModel(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	self, meta, err := s.loadSelfModel(ctx)
	if err != nil {
		self = gochu.SelfModel{Available: false, Reason: "The self-model endpoint could not be read."}
	}
	var metrics *gochu.Metrics
	if v, _, err := s.loadMetrics(ctx); err == nil {
		metrics = &v
	}
	base := s.base(r, "/self-model", "Self-model — gochu.", "Gochu's measured capabilities and limitations, distinguished from self-report.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "selfmodel", SelfModelPage{Base: base, Self: self, Metrics: metrics})
}

// ----------------------------------------------------------------------- status

type StatusPage struct {
	Base
	Health          *gochu.Health
	Status          *gochu.StatusEnvelope
	StatusData      *gochu.StatusData
	Metrics         *gochu.Metrics
	Capabilities    *gochu.Capabilities
	Sync            *gochu.Sync
	Cache           cache.Stats
	UpstreamLatency time.Duration
	LastError       string
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()

	start := time.Now()
	health, hmeta, herr := s.loadHealth(ctx)
	latency := time.Since(start)

	statusEnv, _, _ := s.loadStatus(ctx)
	metrics, _, _ := s.loadMetrics(ctx)
	caps, _, _ := s.loadCapabilities(ctx)
	sync, _, _ := s.loadSync(ctx)

	var statusData *gochu.StatusData
	if statusEnv.Status != nil {
		if v, err := gochu.ParseStatus(statusEnv.Status); err == nil {
			statusData = v
		}
	}
	base := s.base(r, "/status", "Status — gochu.", "Operational state, API health, cache and runtime details. Secondary to the research record.")
	base.Freshness = s.freshness(ctx, hmeta)
	if herr != nil && hmeta.Source == "" {
		base.Freshness = s.freshness(ctx, cache.Meta{Err: herr})
	}
	lastErr := ""
	if herr != nil {
		lastErr = upstreamErrorLabel(herr)
	}
	s.render(w, r, "status", StatusPage{
		Base:            base,
		Health:          &health,
		Status:          &statusEnv,
		StatusData:      statusData,
		Metrics:         &metrics,
		Capabilities:    &caps,
		Sync:            sync,
		Cache:           s.store.Stats(),
		UpstreamLatency: latency,
		LastError:       lastErr,
	})
}
