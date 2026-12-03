# Security

## Threat model

Assets: the Gochu API bearer token; canonical research records; Gochu-generated artifacts; the cluster namespace; the public site's integrity.

Adversaries: a network attacker on the public path; a malicious or compromised artifact; untrusted model-authored text; a crafted request to the observatory; an accidental misconfiguration.

Out of scope for v1: remote operational controls (none exist), user accounts/login (the site is public by explicit decision), and multi-tenant isolation.

## Boundaries

- Gochu remains on the workstation. The observatory is a separate process in k3s and talks only to the read-only `/v1` API.
- No SQLite, workspace mount, SSH, shell, scheduler or model calls from the observatory.
- The API token is an environment value from a Kubernetes Secret. It is never templated, logged, cached, placed in URLs or sent to the browser.
- No write/control endpoints exist. Search is GET-only. Artifact content is GET/HEAD by opaque ID.

## Startup and configuration

- `GOCHU_API_URL` is a fixed, validated base: http/https, no userinfo/query/fragment, path ends in `/v1`.
- A non-loopback base URL without `GOCHU_API_TOKEN` is a startup error (fail closed).
- Tokens must be at least 16 characters; the API's generated tokens are 32 random bytes.
- Redirects are not followed; proxy environment variables are ignored; request bodies are capped (8 MiB JSON, 50 MiB artifacts).

## Rendering untrusted content

- `html/template` auto-escapes all view data.
- Markdown uses goldmark with raw HTML rendered as inert, escaped text (not executed), followed by a strict bluemonday policy.
- Allowed elements are a small reading set; raw images, iframes, scripts, styles and event handlers are removed.
- Links allow `http`, `https`, `mailto` and relative URLs; `javascript:`, `data:`, `file:` and protocol-relative links are rejected; external links get `nofollow`.
- Model text, tool arguments, stdout/stderr and raw JSON are rendered as escaped `<pre>` with length caps. They are never executed.
- Only `internal/markdown` may construct `template.HTML`, and only after sanitization. Templates never mark record text as trusted.

## HTTP headers

```text
Content-Security-Policy: default-src 'none'; img-src 'self' data:; style-src 'self';
  script-src 'self'; font-src 'self'; connect-src 'self'; form-action 'self';
  frame-ancestors 'none'; base-uri 'none'; object-src 'none'
Referrer-Policy: no-referrer
X-Content-Type-Options: nosniff
X-Frame-Options: DENY
Cross-Origin-Opener-Policy: same-origin
Cross-Origin-Resource-Policy: same-origin
Permissions-Policy: camera=(), microphone=(), geolocation=(), payment=()
Strict-Transport-Security: max-age=31536000; includeSubDomains   (behind TLS)
```

No inline scripts/styles/event handlers; theme and live JS are external files. Fonts and assets are same-origin. No CDN, analytics or telemetry.

## Artifact handling

- Only `/v1/artifacts/{id}/content` is proxied; caller-supplied paths do not exist.
- The API has already confined the path to `api.artifact_roots`, refused symlinks and opened with `O_NOFOLLOW`; the observatory never touches the filesystem path.
- The proxy independently:
  - inlines only raster PNG/JPEG/GIF/WebP and plain text/JSON/Markdown/CSV/YAML;
  - forces HTML/XHTML/SVG/JS/XML/WASM to `application/octet-stream` attachment;
  - sets `nosniff`, a sandbox CSP and CORP;
  - caps size at 50 MiB and streams;
  - preserves ETag/Last-Modified and returns 304.
- Artifact metadata is cached; artifact bytes are not persisted in v1. An offline artifact page shows metadata and “content unavailable,” never a fabricated file.

## Caching

- Snapshots are normalized JSON, atomic temp+rename, mode 0600, under `/var/cache/gochu`.
- No tokens, cookies, raw upstream payloads or 4xx/5xx bodies are cached.
- Cache keys are SHA-256 filenames; max 64 MiB / 500 files.
- Cached views are labeled; stale status is never presented as current activity.

## Rate limiting and abuse

- Per-IP token bucket for `/api/live` and archive search (60/min, burst 12), with `X-Forwarded-For` trusted only because ingress is restricted to the Caddy namespace.
- Static assets are immutable and exempt.
- Caddy has no rate-limit plugin; the app limiter is the control for these endpoints. Static-asset DoS is accepted for this personal site.
- Request/response timeouts, bounded upstream concurrency and a 12s page budget.

## Logging

- Structured logs: method, path (no query), status, bytes, duration, request ID.
- Never tokens, cookies, passwords, request bodies, research text or upstream bodies.
- Internal error details stay in server logs; public errors are generic and include a request ID.

## Kubernetes

- Namespace PSA `restricted`, version `latest`.
- `runAsNonRoot`/UID 65532, `seccompProfile: RuntimeDefault`, `allowPrivilegeEscalation: false`, `readOnlyRootFilesystem: true`, drop ALL capabilities.
- `automountServiceAccountToken: false`; no RBAC.
- Default-deny NetworkPolicy; ingress only from `web` (Caddy) and node CIDR for kubelet probes; egress only DNS and the Gochu API IP/port.
- Resource requests/limits; one replica; cache PVC with prune protection.
- No Ingress, no cert-manager, no new MetalLB address.

## Public exposure

`gochu.erik-schuetze.dev` is public by explicit user authorization. The site is read-only, sanitized and has no controls. If privacy is desired later, add Caddy `basic_auth` or an app login as a separate, reviewed change; do not weaken the read-only boundary.

## Supply chain

- Vendored Go modules and `go.sum`.
- Pinned base images/actions where practical; GHCR image pinned by digest in homecluster.
- Fonts committed with OFL licenses and SHA-256 hashes.
- CI runs `gofmt`, `go vet`, `go test -race`; a grep check for `database/sql`, SQLite, `os/exec` and SSH imports is recommended.

## Verification

```sh
go test -race ./...
scripts/verify-headers.sh http://127.0.0.1:8090
# Sentinel: grep rendered HTML/JS/logs for the token value; expect no matches.
```
