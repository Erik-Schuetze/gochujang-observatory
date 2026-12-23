package config

import "testing"

func TestLoadDefaults(t *testing.T) {
	t.Setenv("GOCHUJANG_API_URL", "")
	t.Setenv("GOCHUJANG_API_TOKEN", "")
	t.Setenv("OBSERVATORY_PUBLIC_URL", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseURL.String() != "http://127.0.0.1:8091/v1" {
		t.Fatalf("base=%s", cfg.BaseURL)
	}
	if cfg.Addr != ":8090" {
		t.Fatalf("addr=%s", cfg.Addr)
	}
}

func TestRemoteRequiresToken(t *testing.T) {
	t.Setenv("GOCHUJANG_API_URL", "http://192.0.2.10:8091/v1")
	t.Setenv("GOCHUJANG_API_TOKEN", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected an error without a token")
	}
	t.Setenv("GOCHUJANG_API_TOKEN", "0123456789abcdef0123456789abcdef")
	if _, err := Load(); err != nil {
		t.Fatalf("unexpected error with token: %v", err)
	}
}

func TestRejectsBadPathsAndSchemes(t *testing.T) {
	t.Setenv("GOCHUJANG_API_TOKEN", "")
	t.Setenv("GOCHUJANG_API_URL", "ftp://127.0.0.1:8091/v1")
	if _, err := Load(); err == nil {
		t.Fatal("accepted a non-http scheme")
	}
	t.Setenv("GOCHUJANG_API_URL", "http://127.0.0.1:8091/api")
	if _, err := Load(); err == nil {
		t.Fatal("accepted a path without /v1")
	}
	t.Setenv("GOCHUJANG_API_URL", "http://user:pass@127.0.0.1:8091/v1")
	if _, err := Load(); err == nil {
		t.Fatal("accepted credentials in the base URL")
	}
}
