package web

import (
	"net/http"
	"path/filepath"
	"time"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

// -------------------------------------------------------------------- self-model

type SelfModelPage struct {
	Base
	Self    gochujang.SelfModel
	Metrics *gochujang.Metrics
}

func (s *Server) selfModel(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.reqCtx(r)
	defer cancel()
	self, meta, err := s.loadSelfModel(ctx)
	if err != nil {
		self = gochujang.SelfModel{Available: false, Reason: "The self-model endpoint could not be read."}
	}
	var metrics *gochujang.Metrics
	if v, _, err := s.loadMetrics(ctx); err == nil {
		metrics = &v
	}
	base := s.base(r, "/self-model", "Self-model — gochujang.", "Gochu's harness-owned measurements of capability and limitations.")
	base.Freshness = s.freshness(ctx, meta)
	s.render(w, r, "selfmodel", SelfModelPage{Base: base, Self: self, Metrics: metrics})
}

// ----------------------------------------------------------------------- status

type StatusPage struct {
	Base
	Health          *gochujang.Health
	Status          *gochujang.StatusEnvelope
	StatusData      *gochujang.StatusData
	Metrics         *gochujang.Metrics
	Capabilities    *gochujang.Capabilities
	Sync            *gochujang.Sync
	Cache           cache.Stats
	CacheDirLabel   string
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

	var statusData *gochujang.StatusData
	if statusEnv.Status != nil {
		if v, err := gochujang.ParseStatus(statusEnv.Status); err == nil {
			statusData = v
		}
	}
	base := s.base(r, "/status", "Status — gochujang.", "Operational state, API health, cache and runtime details. Secondary to the research record.")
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
		CacheDirLabel:   cacheDirLabel(s.store.Dir()),
		UpstreamLatency: latency,
		LastError:       lastErr,
	})
}

// cacheDirLabel keeps container-internal absolute paths out of the public
// status page. The basename still tells an operator which volume is mounted.
func cacheDirLabel(dir string) string {
	if dir == "" {
		return "memory only"
	}
	base := filepath.Base(filepath.Clean(dir))
	if base == "." || base == string(filepath.Separator) {
		return "cache volume"
	}
	return base
}
