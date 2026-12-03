# gochu.

**An observatory for an artificial naturalist.** A read-only web instrument for watching Gochu observe, question, hypothesize, experiment and accumulate research over time.

Gochu is an autonomous research agent running on a workstation. It produces canonical records in SQLite and exposes them through a separate, read-only HTTP API (`bin/gochu-api`, `/v1`). This repository consumes that API and renders it as a public research publication — never by reading the database, mounting the workspace or controlling the agent.

- Production host (once deployed): <https://gochu.erik-schuetze.dev>
- Sibling infrastructure: `../homecluster` (k3s + Argo CD + Caddy)
- Gochu implementation and API contract: `../gochujang/docs/API.md`

## What it is — and is not

**Is:** a server-rendered, read-only observatory of questions, observations, hypotheses, predictions, experiments, artifacts, memory and operational state. It distinguishes live data from cached snapshots, model-authored text from harness records, and mock/calibration work from genuine exploration.

**Is not:** a control panel, scheduler, dashboard of productivity, AI employee manager, or a system that summarizes research with another language model. There is no write path, no login and no remote control. The Gochu bearer token stays in the server process and a Kubernetes Secret.

## Architecture

```text
Browser
  │  HTML, CSS, small vanilla JS (no framework)
  ▼
gochu.erik-schuetze.dev  ──  Caddy (TLS, public)  ──  Kubernetes Service
  │
  ▼
Go observatory pod :8090
  ├─ server-rendered templates + embedded CSS/fonts (no CDN)
  ├─ in-memory + disk snapshot cache (stale-while-error)
  ├─ Markdown/HTML sanitizer + CSP + artifact proxy
  └─ bearer-authenticated GET requests, fixed base URL
        │
        ▼
Gochu API :8091  (on the workstation, read-only, SQLite mode=ro)
        │
        ▼
Canonical research records (SQLite, harness-owned)
```

The observatory has no database, Redis, queue or message broker. Its only state is a small JSON snapshot cache.

## Quick start

Prerequisites: Go 1.27+, a running Gochu API on loopback (or LAN with a token), and Chromium for screenshots.

```sh
# In ../gochujang, with the API configured:
./bin/gochu-api --check
GOCHU_API_TOKEN='...' ./bin/gochu-api --port 8092

# In this repository:
GOCHU_API_URL='http://127.0.0.1:8092/v1' \
GOCHU_API_TOKEN='...' \
OBSERVATORY_ADDR=':8090' \
OBSERVATORY_CACHE_DIR='.cache' \
OBSERVATORY_PUBLIC_URL='http://localhost:8090' \
go run ./cmd/observatory

# Verify
curl -s http://127.0.0.1:8090/healthz
curl -s http://127.0.0.1:8090/api/live | jq .
scripts/screenshots.sh
```

Never commit `GOCHU_API_TOKEN`. The app fails closed if `GOCHU_API_URL` is non-loopback and no token is configured.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `GOCHU_API_URL` | `http://127.0.0.1:8091/v1` | Fixed API base; path must end in `/v1`. No user-supplied URLs. |
| `GOCHU_API_TOKEN` | — | Bearer token. Required for non-loopback URLs; ≥16 chars. |
| `GOCHU_API_TIMEOUT` | `6s` | Upstream request timeout (max 30s). |
| `OBSERVATORY_ADDR` | `:8090` | Listen address. |
| `OBSERVATORY_CACHE_DIR` | `.cache` | Snapshot directory; falls back to memory if unwritable. |
| `OBSERVATORY_PUBLIC_URL` | `http://localhost:8090` | Canonical URL/HSTS decision. |
| `OBSERVATORY_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error`. |
| `OBSERVATORY_TRUST_PROXY` | `true` | Trust `X-Forwarded-For` from the restricted Caddy ingress. |

Build metadata is injected with `-ldflags -X main.version=... -X main.commit=...`.

## API integration

The observatory uses only these read-only endpoints: `health`, `capabilities`, `status`, `current`, `metrics`, `sessions`, `activity`, `steps/{id}`, `observations`, `questions`, `questions/{id}/thread`, `threads`, `theories`, `predictions`, `revisions`, `surprises`, `experiments`, `experiment-runs`, `episodes`, `notes`, `retrieval-log`, `artifacts`, `artifacts/{id}`, `artifacts/{id}/content`, `memory`, `memory/search`, `skills`, `self-model`.

The API's `provenance` (`real`, `mock`, `calibration`, `unknown`) and `trust` (`harness`, `local`, `compute`, `external`) are displayed as recorded. Model-authored text and harness-generated fallback episodes are labeled. The synthetic world is labeled as a calibration instrument.

See [`docs/API-INTEGRATION.md`](docs/API-INTEGRATION.md) for the endpoint map, cache TTLs, offline state machine and observed data.

## Security and privacy

- Read-only: no mutation endpoints, controls or forms beyond GET search.
- The Gochu token is server-side only; never templated, logged, cached or sent to the browser.
- Markdown is rendered with raw HTML as inert text, then sanitized again with bluemonday.
- Strict CSP, `nosniff`, `Referrer-Policy: no-referrer`, frame denial, Permissions-Policy, HSTS behind TLS.
- Artifacts are proxied by immutable ID; HTML/SVG/JS/XML are forced to attachment; the observatory never executes generated code.
- A small per-IP limiter protects live polling and archive search. Caddy is the only ingress.
- The public deployment is a deliberate choice; the initial app has no login. Do not add write or control endpoints without a separate security review.

See [`docs/SECURITY.md`](docs/SECURITY.md).

## Repository layout

```text
cmd/observatory/       server entrypoint
cmd/apiprobe/          dev-only GET-only contract recorder (not in the image)
internal/config/       env parsing and fail-closed validation
internal/gochu/        typed API client, wire DTOs, normalization
internal/cache/        memory+disk snapshots, TTL, stale-while-error
internal/markdown/     goldmark + bluemonday sanitizer + chroma
internal/chart/        server-rendered SVG probe figure
internal/web/          routes, middleware, handlers, embedded templates
web/static/            CSS, theme/live JS, locally hosted WOFF2, OFL licenses
web/embed.go           static asset embedding
docs/                  design, API, deployment, security, verification
scripts/               contrast, screenshots, header checks
```

## Verification

```sh
gofmt -l cmd internal web
go vet ./...
go test -race ./...
python3 scripts/contrast.py
scripts/verify-headers.sh http://127.0.0.1:8090
scripts/screenshots.sh
```

The verification record, including real-data and offline tests, is in [`docs/VERIFICATION.md`](docs/VERIFICATION.md).

## Deployment

The image is built by GitHub Actions and published to `ghcr.io/erik-schuetze/gochujang-observatory` (`sha-578b384`, digest recorded in `docs/DEPLOYMENT.md`). The homecluster manifests are prepared in PR #32 and intentionally left open for review; no observatory workload is running yet. When merged, the app runs in the `gochu-observatory` namespace behind Caddy at `gochu.erik-schuetze.dev`, with a small Longhorn cache PVC and a default-deny NetworkPolicy.

See [`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md).

**Known follow-up:** pods currently cannot route to the workstation (`192.168.1.76`). The deployed site will honestly show “Gochu unreachable — no cached data” until the LAN route/firewall (or tunnel) is added. The application needs no code change for that follow-up; only `GOCHU_API_URL`/NetworkPolicy and the Gochu API bind/allowlist.

## Design

The Naturalist's Notebook: warm paper, ink, gochu red and muted moss; Source Serif 4 for investigation titles, Inter for reading and navigation, JetBrains Mono for timestamps and measurements; sharp geometry, fine rules, selective hard offsets, and graph paper only where measurement belongs. Light and dark themes use verified WCAG AA token pairs. No external fonts, CDNs, analytics or gradients.

See [`docs/DESIGN.md`](docs/DESIGN.md).

## Honest gaps

- No experiments, artifacts, predictions, theories, skills or self-model measurements exist yet; the pages state this rather than filling the space.
- Atlas is deferred: the derived graph is too sparse to visualize responsibly.
- Math/TeX is deferred until structured math appears in records.
- The human clean-session report is not a canonical record and is not served.
- The deployed cluster cannot yet reach the workstation; live data is a follow-up.

Gochu is the organism. The observatory is an instrument for observing it.
