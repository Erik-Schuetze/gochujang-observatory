package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/config"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/markdown"
	webassets "github.com/Erik-Schuetze/gochujang-observatory/web"
	"golang.org/x/time/rate"
)

//go:embed templates/*.html
var templateFS embed.FS

type ctxKey int

const requestIDKey ctxKey = 1

// requestIDPattern is the only client-supplied request-id shape the server
// echoes. Anything else is replaced, so a caller can never inject arbitrary
// text into response headers or logs.
var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

type Server struct {
	cfg       config.Config
	client    *gochujang.Client
	store     *cache.Store
	md        *markdown.Renderer
	templates *template.Template
	static    http.Handler
	log       *slog.Logger
	limiter   *ipLimiter
	started   time.Time
}

func New(cfg config.Config, client *gochujang.Client, store *cache.Store, log *slog.Logger) (*Server, error) {
	md := markdown.New()
	tmpl, err := template.New("root").Funcs(FuncMap(md)).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}
	sub, err := fs.Sub(webassets.FS, "static")
	if err != nil {
		return nil, fmt.Errorf("static assets: %w", err)
	}
	fileServer := http.FileServer(http.FS(sub))
	static := http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		fileServer.ServeHTTP(w, r)
	}))

	s := &Server{
		cfg:       cfg,
		client:    client,
		store:     store,
		md:        md,
		templates: tmpl,
		static:    static,
		log:       log,
		limiter:   newIPLimiter(rate.Every(time.Second), 12),
		started:   cfg.StartedAt,
	}
	go s.limiter.cleanupLoop(10 * time.Minute)
	return s, nil
}

func init() {
	_ = mime.AddExtensionType(".woff2", "font/woff2")
	_ = mime.AddExtensionType(".woff", "font/woff")
	_ = mime.AddExtensionType(".svg", "image/svg+xml")
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.routes(mux)
	var h http.Handler = mux
	h = s.withRecovery(h)
	h = s.withLogging(h)
	h = s.withRequestID(h)
	h = s.withSecurityHeaders(h)
	h = s.withTrailingSlash(h)
	return h
}

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /sessions", s.sessions)
	mux.HandleFunc("GET /sessions/{id}", s.session)
	mux.HandleFunc("GET /sessions/{id}/raw", s.sessionRaw)
	mux.HandleFunc("GET /episodes/{id}", s.episode)
	mux.HandleFunc("GET /notes", s.notes)
	mux.HandleFunc("GET /notes/{id}", s.note)
	mux.HandleFunc("GET /questions", s.questions)
	mux.HandleFunc("GET /questions/{id}", s.question)
	mux.HandleFunc("GET /observations", s.observations)
	mux.HandleFunc("GET /observations/{id}", s.observation)
	mux.HandleFunc("GET /artifacts", s.artifacts)
	mux.HandleFunc("GET /artifacts/{id}", s.artifact)
	mux.HandleFunc("GET /artifacts/{id}/content", s.artifactContent)
	mux.HandleFunc("GET /activity", s.activity)
	mux.HandleFunc("GET /activity/{id}", s.activityDetail)
	mux.HandleFunc("GET /archive", s.archive)
	mux.HandleFunc("GET /status", s.status)
	mux.HandleFunc("GET /about", s.about)
	mux.HandleFunc("GET /api/live", s.apiLive)
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /robots.txt", s.robots)
	mux.Handle("GET /static/", s.static)
	// Exact /static has no content. Answering it directly avoids the
	// ServeMux 307 to /static/ colliding with the trailing-slash middleware's
	// 308 back to /static (an infinite redirect loop).
	mux.HandleFunc("GET /static", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})

	// Redirects from the earlier information architecture.
	mux.HandleFunc("GET /journal", redirectTo("/sessions"))
	mux.HandleFunc("GET /investigations", redirectTo("/questions"))
	mux.HandleFunc("GET /investigations/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !gochujang.ValidID(id) {
			s.notFound(w, r)
			return
		}
		http.Redirect(w, r, "/questions/"+id, http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /laboratory", redirectTo("/artifacts"))
	mux.HandleFunc("GET /laboratory/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !gochujang.ValidID(id) {
			s.notFound(w, r)
			return
		}
		http.Redirect(w, r, "/artifacts/"+id, http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /laboratory/artifacts/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !gochujang.ValidID(id) {
			s.notFound(w, r)
			return
		}
		http.Redirect(w, r, "/artifacts/"+id+"/content", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /self-model", redirectTo("/status"))
	mux.HandleFunc("/", s.notFound)
}

func redirectTo(target string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target, http.StatusMovedPermanently)
	}
}

// ------------------------------------------------------------------ middleware

// isStaticPath reports whether path belongs to the embedded asset tree. Those
// paths must never be rewritten by the trailing-slash middleware.
func isStaticPath(path string) bool {
	return path == "/static" || strings.HasPrefix(path, "/static/")
}

func (s *Server) withTrailingSlash(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/") && !isStaticPath(r.URL.Path) {
			u := *r.URL
			u.Path = strings.TrimRight(u.Path, "/")
			http.Redirect(w, r, u.String(), http.StatusPermanentRedirect)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if !requestIDPattern.MatchString(id) {
			var b [8]byte
			if _, err := rand.Read(b[:]); err == nil {
				id = hex.EncodeToString(b[:])
			} else {
				id = fmt.Sprintf("%d", time.Now().UnixNano())
			}
		}
		w.Header().Set("X-Request-Id", id)
		ctx := context.WithValue(r.Context(), requestIDKey, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func requestID(r *http.Request) string {
	if v, ok := r.Context().Value(requestIDKey).(string); ok {
		return v
	}
	return ""
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += n
	return n, err
}

func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		status := sw.status
		if status == 0 {
			status = http.StatusOK
		}
		s.log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", status,
			"bytes", sw.bytes,
			"duration_ms", time.Since(start).Milliseconds(),
			"request_id", requestID(r),
		)
	})
}

func (s *Server) withRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				s.log.Error("panic", "value", v, "path", r.URL.Path, "request_id", requestID(r), "stack", string(debug.Stack()))
				s.renderError(w, r, http.StatusInternalServerError, "The observatory could not render this page.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; style-src 'self'; script-src 'self'; font-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		if r.Header.Get("X-Forwarded-Proto") == "https" || strings.HasPrefix(s.cfg.PublicURL, "https://") {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if first != "" {
				return first
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ------------------------------------------------------------------ responses

func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, data any) {
	var buf bytes.Buffer
	if err := s.templates.ExecuteTemplate(&buf, name, data); err != nil {
		s.log.Error("template render failed", "template", name, "err", err, "request_id", requestID(r))
		s.renderError(w, r, http.StatusInternalServerError, "The observatory could not render this page.")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(buf.Bytes())
	}
}

func (s *Server) renderStatus(w http.ResponseWriter, r *http.Request, status int, name string, data any) {
	var buf bytes.Buffer
	if err := s.templates.ExecuteTemplate(&buf, name, data); err != nil {
		s.log.Error("template render failed", "template", name, "err", err, "request_id", requestID(r))
		http.Error(w, "The observatory could not render this page.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(buf.Bytes())
	}
}

func (s *Server) renderError(w http.ResponseWriter, r *http.Request, status int, message string) {
	base := newBase(r.URL.Path, "Error", "", s.cfg.Version, s.cfg.Commit, s.assetVersion())
	base.RequestID = requestID(r)
	s.renderStatus(w, r, status, "error", ErrorPage{Base: base, Message: message})
}

func (s *Server) writeJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(v)
}

func (s *Server) assetVersion() string {
	if s.cfg.Version != "" && s.cfg.Version != "dev" {
		return s.cfg.Version
	}
	return "20261203"
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, r, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": s.cfg.Version,
		"uptime":  time.Since(s.started).Seconds(),
	})
}

func (s *Server) robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write([]byte("User-agent: *\nAllow: /\n"))
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	base := newBase(r.URL.Path, "Not found", "", s.cfg.Version, s.cfg.Commit, s.assetVersion())
	base.RequestID = requestID(r)
	s.renderStatus(w, r, http.StatusNotFound, "notfound", NotFoundPage{Base: base})
}

// ------------------------------------------------------------------ limiter

type ipLimiter struct {
	mu    sync.Mutex
	m     map[string]*limitEntry
	limit rate.Limit
	burst int
}

type limitEntry struct {
	lim  *rate.Limiter
	seen time.Time
}

func newIPLimiter(limit rate.Limit, burst int) *ipLimiter {
	return &ipLimiter{m: make(map[string]*limitEntry), limit: limit, burst: burst}
}

func (l *ipLimiter) Allow(ip string) bool {
	if ip == "" {
		ip = "unknown"
	}
	l.mu.Lock()
	e, ok := l.m[ip]
	if !ok {
		e = &limitEntry{lim: rate.NewLimiter(l.limit, l.burst)}
		l.m[ip] = e
	}
	e.seen = time.Now()
	l.mu.Unlock()
	return e.lim.Allow()
}

func (l *ipLimiter) cleanupLoop(every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for range t.C {
		cutoff := time.Now().Add(-30 * time.Minute)
		l.mu.Lock()
		for ip, e := range l.m {
			if e.seen.Before(cutoff) {
				delete(l.m, ip)
			}
		}
		l.mu.Unlock()
	}
}
