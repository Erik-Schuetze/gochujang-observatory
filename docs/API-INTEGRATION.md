# API integration

The observatory's only integration boundary is Gochu's read-only HTTP API. It never opens SQLite, mounts the Gochu workspace, uses SSH, or starts/stops the agent.

Contract source: `../gochujang/docs/API.md` and `../gochujang/docs/openapi.json`. Base: `http://<host>:8091/v1`.

## Authentication and transport

- `Authorization: Bearer <token>` (the client also accepts `X-API-Key` on the Gochu side; the observatory uses Bearer).
- Loopback can run without a token. Any non-loopback URL requires a token; the observatory exits at startup if one is missing. Generated tokens are 32 random bytes.
- The client disables redirects, ignores proxy environment variables, and uses a fixed base URL. There is no user-supplied URL or proxy endpoint.
- Timeouts: 3s dial/TLS, 5s response headers, 6s total by default. JSON bodies are capped at 8 MiB; artifact streams at 50 MiB.
- `GET` only. IDs are validated with `^(S|OBS|Q|T|P|REV|SUP|EXP|RUN|EP|ART|N|A)-[a-f0-9]{16}$`; step IDs are positive integers.

## Response conventions

Every object has `object`; lists have `object:list`, `resource`, `generated_at`, `items` and `pagination{limit,offset,total,returned,has_more,order}`. Database `_json` columns are already parsed into `features`, `params`, `origin`, `target`, `expected`, `detail`, `manifest`, `result`, `metrics`, `config`, `budget` and `model_meta`.

The client tolerates additive fields. If a known field is malformed, the record is marked partially decoded rather than dropped.

## Endpoints used

| Page/surface | Gochu endpoints |
|---|---|
| Home | `/v1/current`; fallback `/v1/status`, `/v1/health` |
| Journal | `/v1/sessions?provenance=real`, `/v1/episodes`, `/v1/notes`, `/v1/questions`, `/v1/observations`, optional `/v1/activity` |
| Session | `/v1/sessions/{id}`, filtered episodes/notes/questions/observations/activity |
| Raw activity | `/v1/activity`, `/v1/steps/{id}` |
| Investigations | `/v1/threads`, `/v1/questions`, `/v1/sessions` (provenance map) |
| Investigation | `/v1/questions/{id}/thread`, notes/episodes for its session, synthetic probes for the figure |
| Field notes | `/v1/observations`, `/v1/sessions` |
| Laboratory | `/v1/experiments`, `/v1/experiment-runs`, `/v1/artifacts`, `/v1/predictions`, `/v1/activity?kind=python_run`, `/v1/steps/{id}` |
| Experiment | `/v1/experiments/{id}`, runs, artifacts by manifest |
| Artifact | `/v1/artifacts/{id}`, `/v1/artifacts/{id}/content` |
| Archive | `/v1/memory`, `/v1/memory/search`, `/v1/skills`, `/v1/retrieval-log`, list endpoints |
| Self-model | `/v1/self-model`, `/v1/metrics` |
| Status | `/v1/health`, `/v1/status`, `/v1/metrics`, `/v1/capabilities` |

Home intentionally uses `/v1/current` as the single aggregation rather than fanning out into every list.

## Provenance and trust

`provenance` is derived by the harness, not by the observatory:

| Value | Meaning | UI label |
|---|---|---|
| `real` | local llama model, not mock/calibration | “Real session” |
| `mock` | trigger/mode mock, or model kind mock | “Mock/plumbing session” |
| `calibration` | `mode=synthetic` or trigger calibration | “Calibration session” |
| `unknown` | no harness evidence | “Provenance unknown” |

`trust` is `harness` (synthetic instrument), `local` (host measurements), `compute` (sandbox) or `external` (web). Evidence balance is a diagnostic, not a score.

The observatory never infers “genuine” from research prose. Model-authored notes, episodes and assistant text are labeled. Episodes tagged `harness-generated` are fallback records, not model checkpoints. Synthetic observations carry a calibration notice.

## Cache and offline state machine

Snapshots are normalized JSON, written atomically (0600) to `/var/cache/gochu`, never raw upstream payloads, credentials or error bodies. Cache keys are hashed and include the endpoint and canonical query. A 64 MiB / 500-file LRU bound applies.

| Resource | TTL | Max stale |
|---|---|---|
| health/status/current/live | 0–10s | 1h |
| metrics | 15s | 1h |
| sessions/activity | 30s | 24h |
| steps/{id} | 5m | 7d |
| observations | 30s list / 5m item | 24h |
| questions/threads | 60s / 30s | 24h |
| theories/predictions/revisions/surprises | 60s | 24h |
| experiments/runs | 60s | 24h |
| episodes/notes | 60s / 5m | 24h |
| artifacts metadata | 60s | 24h |
| memory/search | 60s / no cache | 24h / — |
| self-model/capabilities | 5m | 24h |

State transitions per page:

```text
live ──failure──► cached (within max stale) ──success──► live
  │                    │
  │                    └── older than max stale ──► unavailable
  ├── status export older than threshold ──► stale
  ├── 503 with a complete body ──► degraded-db (“API reachable, database unavailable”)
  ├── 401/403 ──► auth-error (“API rejected credentials”)
  └── network failure with no snapshot ──► offline
```

Freshness is computed from the harness status export's `generated_at`, not from the observatory's fetch time. A cached snapshot that says `running` is rendered as “last reported running at …; current state unknown.” The Home live poll (`/api/live`) returns a small JSON and updates only the status strip; it never reorders content.

`/v1/health` may return 503 with a complete body. The client decodes it and the Status page distinguishes database unavailability from API unreachability.

## Artifact proxy

The browser never calls Gochu directly. `/laboratory/artifacts/{id}/content` validates the ID, calls `/v1/artifacts/{id}/content`, and:

- forwards `If-None-Match`, preserves `ETag`/`Last-Modified`, returns 304 with no body;
- preserves `Content-Length`, no Range;
- inlines only raster images and plain text/JSON/Markdown/CSV/YAML;
- forces HTML/XHTML/SVG/JS/XML/WASM to `application/octet-stream` attachment;
- sets `nosniff`, `Content-Security-Policy: default-src 'none'; sandbox`, CORP and a private cache policy;
- caps at 50 MiB and streams;
- never uses the artifact `path` for filesystem access.

## Observed real data (2026-12-03)

- 2 real model sessions: `S-8d98db3edf1ba5ba` (`budget_exhausted`, 17 observations) and `S-a298f648b0abef77` (`token_budget`, 22 observations).
- 39 observations total: 35 synthetic probe draws, 4 local host measurements.
- 1 formal open question (`Q-34b113faab99b166`), 2 model-authored notes (one self-correction), 2 episodes (one harness-generated fallback with `no-checkpoint`).
- 0 theories, predictions, revisions, surprises, experiments, runs, artifacts, skills; `/v1/self-model` is `available:false`.
- The first session’s least-squares fit is an ad hoc `python_run` step (29), not a frozen experiment.
- The second session attempted the dense-grid plan, exhausted its token budget, and ended without a checkpoint.

## Documented gaps

- No canonical findings table; notes/episodes/experiment conclusions are used with precise labels.
- No math/TeX fields; KaTeX is deferred.
- No experiments/artifacts/self-model yet; empty states are explicit.
- The clean-session report is not a canonical record and is not served.
- The cluster cannot reach the workstation; live cluster data is a follow-up.
