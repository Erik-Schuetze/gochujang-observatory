// Package config loads the observatory's process configuration.
//
// The observatory speaks only to Gochujang's read-only HTTP API. The API base URL
// is fixed at startup and is never influenced by request data.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"
)

type Config struct {
	Addr       string
	BaseURL    *url.URL
	APIToken   string
	Timeout    time.Duration
	CacheDir   string
	PublicURL  string
	LogLevel   string
	TrustProxy bool
	Version    string
	Commit     string
	StartedAt  time.Time
}

func Load() (Config, error) {
	cfg := Config{
		Addr:       env("OBSERVATORY_ADDR", ":8090"),
		APIToken:   strings.TrimSpace(os.Getenv("GOCHUJANG_API_TOKEN")),
		CacheDir:   env("OBSERVATORY_CACHE_DIR", ".cache"),
		PublicURL:  strings.TrimRight(env("OBSERVATORY_PUBLIC_URL", "http://localhost:8090"), "/"),
		LogLevel:   strings.ToLower(env("OBSERVATORY_LOG_LEVEL", "info")),
		TrustProxy: envBool("OBSERVATORY_TRUST_PROXY", true),
		StartedAt:  time.Now().UTC(),
	}

	timeout, err := time.ParseDuration(env("GOCHUJANG_API_TIMEOUT", "6s"))
	if err != nil || timeout <= 0 || timeout > 30*time.Second {
		return cfg, fmt.Errorf("GOCHUJANG_API_TIMEOUT must be a duration between 0 and 30s")
	}
	cfg.Timeout = timeout

	raw := strings.TrimSpace(env("GOCHUJANG_API_URL", "http://127.0.0.1:8091/v1"))
	u, err := url.Parse(raw)
	if err != nil {
		return cfg, fmt.Errorf("GOCHUJANG_API_URL is not a URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return cfg, errors.New("GOCHUJANG_API_URL must use http or https")
	}
	if u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return cfg, errors.New("GOCHUJANG_API_URL must be a bare origin and path, without credentials, query or fragment")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if u.Path == "" {
		u.Path = "/v1"
	}
	if !strings.HasSuffix(u.Path, "/v1") {
		return cfg, errors.New("GOCHUJANG_API_URL path must end in /v1")
	}
	cfg.BaseURL = u

	if cfg.PublicURL == "" {
		return cfg, errors.New("OBSERVATORY_PUBLIC_URL is empty")
	}
	if !isLoopback(u) && cfg.APIToken == "" {
		return cfg, errors.New("GOCHUJANG_API_TOKEN is required when GOCHUJANG_API_URL is not loopback")
	}
	if len(cfg.APIToken) > 0 && len(cfg.APIToken) < 16 {
		return cfg, errors.New("GOCHUJANG_API_TOKEN must be at least 16 characters")
	}
	return cfg, nil
}

func isLoopback(u *url.URL) bool {
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
