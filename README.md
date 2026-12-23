# gochujang.

**An observatory for an artificial naturalist.** A read-only web instrument for
watching Gochu observe, question, hypothesize, experiment and accumulate
research over time.

Gochu is an autonomous research agent running on a workstation. It produces
canonical records in SQLite and publishes immutable, validated snapshots to the
cluster with a dedicated publisher. This repository contains:

- the **observatory frontend** (`cmd/observatory`), which consumes Gochujang's
  portable read-only API from inside the cluster;
- the **ingestion receiver** (`cmd/gochujang-ingest`), the authenticated upload
  boundary that validates a generation and activates it atomically on durable
  storage.

- Production host: <https://gochujang.erik-schuetze.dev>
- Ingestion endpoint: <https://gochujang-ingest.erik-schuetze.dev/v1/ingest> (token only)
- Sibling infrastructure: `../homecluster` (k3s + Argo CD + Caddy)
- Contracts: `../gochujang/docs/API.md` and `../gochujang/docs/SYNC.md`

## What it is — and is not

**Is:** a server-rendered, read-only observatory of questions, observations,
hypotheses, predictions, experiments, artifacts, memory and operational state.
It distinguishes a freshly replicated snapshot from stale replication and from
cached data, model-authored text from harness records, and mock/calibration work
from genuine exploration. An old “running” status is never presented as current
activity.

**Is not:** a control panel, scheduler, dashboard of productivity, or a system
that summarizes research with another language model. The frontend has no write
path, no login and no remote control. The ingestion endpoint is authenticated,
is not linked from the site, and cannot modify an active generation.

## Architecture

```text
workstation (LAN)                              k3s DMZ
┌──────────────────────────┐  HTTPS/443       ┌───────────────────────────────────┐
│ Gochujang + SQLite (writer)  │ ───────────────► │ Caddy → gochujang-ingest:8092         │
│ snapshot publisher       │  bearer token    │          │ RW Longhorn RWX /data   │
│ local API (systemd)      │                  │          ├─ current.json           │
└──────────────────────────┘                  │          ├─ generations/<id>/…     │
        canonical source                       │          └─ artifacts/<sha256>    │
                                               │ gochujang-api:8091 ── RO /data        │
                                               │          ▲                        │
Browser ── Caddy ── gochujang-observatory:8090 ────┘          │                        │
                                                        observatory ──────────────┘
```

The workstation initiates every connection. The cluster never initiates a
connection into the private LAN. The only writable database is Gochujang's on the
workstation; the cluster stores immutable generations.

## Quick start

Prerequisites: Go 1.27+, a running Gochujang API (local live mode), and Chromium for
screenshots.

```sh
# In ../gochujang, with the API configured:
./bin/gochujang-api --check
GOCHUJANG_API_TOKEN='...' ./bin/gochujang-api --port 8092

# In this repository:
GOCHUJANG_API_URL='http://127.0.0.1:8092/v1' \
GOCHUJANG_API_TOKEN='...' \
OBSERVATORY_ADDR=':8090' \
OBSERVATORY_CACHE_DIR='.cache' \
OBSERVATORY_PUBLIC_URL='http://localhost:8090' \
go run ./cmd/observatory

curl -s http://127.0.0.1:8090/healthz
curl -s http://127.0.0.1:8090/api/live | jq .
```

Ingestion locally:

```sh
GOCHUJANG_INGEST_TOKEN="$(openssl rand -hex 32)" \
GOCHUJANG_INGEST_ROOT=/tmp/gochujang-research \
go run ./cmd/gochujang-ingest
```

Never commit tokens. The observatory fails closed if `GOCHUJANG_API_URL` is
non-loopback and no token is configured; the receiver refuses to start without
an ingest token of at least 32 characters.

## Configuration

Observatory:

| Variable | Default | Meaning |
|---|---|---|
| `GOCHUJANG_API_URL` | `http://127.0.0.1:8091/v1` | Fixed API base; path must end in `/v1`. In the cluster: the `gochujang-api` Service. |
| `GOCHUJANG_API_TOKEN` | — | Bearer token. Required for non-loopback URLs; ≥16 chars. |
| `GOCHUJANG_API_TIMEOUT` | `6s` | Upstream request timeout (max 30s). |
| `OBSERVATORY_ADDR` | `:8090` | Listen address. |
| `OBSERVATORY_CACHE_DIR` | `.cache` | Snapshot directory; falls back to memory if unwritable. |
| `OBSERVATORY_PUBLIC_URL` | `http://localhost:8090` | Canonical URL/HSTS decision. |
| `OBSERVATORY_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error`. |
| `OBSERVATORY_TRUST_PROXY` | `true` | Trust `X-Forwarded-For` from the restricted Caddy ingress. |

Ingestion:

| Variable | Default | Meaning |
|---|---|---|
| `GOCHUJANG_INGEST_TOKEN` / `_FILE` | — | Bearer token for the publisher; required, ≥32 chars. |
| `GOCHUJANG_INGEST_ROOT` | `/data` | Research volume root. |
| `GOCHUJANG_INGEST_ADDR` | `:8092` | Listen address (plain HTTP inside the cluster). |
| `GOCHUJANG_INGEST_RETENTION` | `4` | Predecessors kept in addition to the active generation. |
| `GOCHUJANG_INGEST_STAGING_TTL` | `24h` | Abandoned staging GC age. |
| `GOCHUJANG_INGEST_ARTIFACT_BYTES` | `104857600` | Per-artifact limit (100 MiB). |
| `GOCHUJANG_INGEST_GENERATION_BYTES` | `1073741824` | Per-generation limit (1 GiB). |
| `GOCHUJANG_INGEST_MAX_MANIFEST_BYTES` | `8388608` | Manifest body limit. |

Build metadata is injected with `-ldflags -X main.version=... -X main.commit=...`.

## Replica awareness

In replica mode the API adds a `sync` object to `/v1/health`, `/v1/status`,
`/v1/current`, and serves `/v1/sync`. The frontend renders:

- **Replicated / Recently synchronized** — snapshot available and fresh, with
  the last successful sync time;
- **Replication stale** — no successful publication within
  `sync.stale_after_seconds`;
- **No replication** — no snapshot received;
- **Cached view** — the in-cluster API is unreachable but the observatory has a
  cached response;
- **last known Gochu state** — never “running now”; a replicated `running`
  session is labeled last-reported.

The observatory keeps its cache and offline state machine. See
[`docs/API-INTEGRATION.md`](docs/API-INTEGRATION.md).

## Repository layout

```text
cmd/observatory/       frontend entrypoint
cmd/gochujang-ingest/      authenticated receiver entrypoint
cmd/apiprobe/          dev-only GET-only contract recorder (not in the image)
internal/config/       env parsing and fail-closed validation
internal/gochujang/        typed API client, wire DTOs, normalization, sync
internal/cache/        memory+disk snapshots, TTL, stale-while-error
internal/ingest/       manifest identity, validation, staging, activation, GC
internal/markdown/     goldmark + bluemonday sanitizer + chroma
internal/chart/        server-rendered SVG probe figure
internal/web/          routes, middleware, handlers, embedded templates
web/static/            CSS, theme/live JS, locally hosted WOFF2, OFL licenses
Dockerfile             frontend image (no database dependency)
Dockerfile.ingest      receiver image (modernc.org/sqlite, static)
docs/                  design, API, deployment, security, verification
scripts/               contrast, screenshots, header checks
```

## Security and privacy

- The observatory is read-only: no mutation endpoints, controls or forms beyond
  GET search.
- The API read token is server-side only; never templated, logged, cached or
  sent to the browser. It is a different token from the ingest token.
- The receiver authenticates every data request, caps bodies, validates
  checksums, rejects path traversal/symlinks, and never activates an incomplete
  generation.
- Markdown is rendered with raw HTML as inert text, then sanitized again with
  bluemonday.
- Strict CSP, `nosniff`, `Referrer-Policy: no-referrer`, frame denial,
  Permissions-Policy, HSTS behind TLS.
- Artifacts are proxied by immutable ID; HTML/SVG/JS/XML are forced to
  attachment; generated code is never executed.
- Caddy is the only ingress. NetworkPolicies default-deny and permit no LAN
  egress.

See [`docs/SECURITY.md`](docs/SECURITY.md).

## Verification

```sh
gofmt -l cmd internal web
go vet -mod=vendor ./...
go test -mod=vendor -race ./...
python3 scripts/contrast.py
scripts/verify-headers.sh http://127.0.0.1:8090
```

The verification record, including real-data and offline tests, is in
[`docs/VERIFICATION.md`](docs/VERIFICATION.md).

## Deployment

Two images are built by GitHub Actions and published to
`ghcr.io/erik-schuetze/gochujang-observatory` and
`ghcr.io/erik-schuetze/gochujang-ingest`, pinned by digest in `../homecluster`.
The namespace runs three Deployments behind Caddy:

- `gochujang-observatory` — public frontend, 64 MiB Longhorn RWO cache;
- `gochujang-api` — portable replica API, read-only `gochujang-research` RWX mount;
- `gochujang-ingest` — single-writer receiver, read-write `gochujang-research` mount,
  authenticated through `gochujang-ingest.erik-schuetze.dev`.

The workstation's publisher credential file is `~/.config/gochujang/publish.env`
(mode 0600, never in a repository). See
[`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md) and
`../homecluster/gochujang-observatory/README.md`.

## Design

The Naturalist's Notebook: warm paper, ink, gochujang red and muted moss; Source
Serif 4 for investigation titles, Inter for reading and navigation, JetBrains
Mono for timestamps and measurements; sharp geometry, fine rules, selective hard
offsets, and graph paper only where measurement belongs. Light and dark themes
use verified WCAG AA token pairs. No external fonts, CDNs, analytics or
gradients. This remains a data-delivery change, not a redesign.

See [`docs/DESIGN.md`](docs/DESIGN.md).

Session pages prefer the short title written by Gochujang's post-session
curator (stored in the session's recorded configuration), then a model-authored
episode title, then a plain status label. The observatory itself never calls a
language model and never exposes the title process to Gochu's session context.

## Honest gaps

- No experiments, artifacts, predictions, theories, skills or self-model
  measurements exist yet; the pages state this rather than filling the space.
- Math/TeX is deferred until structured math appears in records.
- The human clean-session report is not a canonical record and is not served.

Gochu is the organism. The observatory is an instrument for observing it.

## License

MIT — see `LICENSE`.
