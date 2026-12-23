# API integration

The observatory has two integration boundaries, both inside the cluster:

1. **Consumption** — it calls Gochujang's portable read-only API at
   `http://gochujang-api.gochujang-observatory.svc.cluster.local:8091/v1` with a bearer
   token. It never reaches the workstation, opens SQLite, uses SSH, or starts
   the agent.
2. **Reception** — `gochujang-ingest` (this repository) accepts snapshots from the
   workstation publisher over HTTPS and writes immutable generations to the
   shared research volume. That wire contract is `../gochujang/docs/SYNC.md`.

The observatory itself remains GET-only. It never talks to the ingestion
service.

## Replica mode and the `sync` metadata

The in-cluster API runs with `GOCHUJANG_API_MODE=replica`, reads `/data/current.json`
once per request, pins that generation, and opens its SQLite snapshot with
`mode=ro&immutable=1`. It has no inference backend, model or research daemon.

The API keeps every existing endpoint and response field. In replica mode it
adds a `sync` object to `/v1/health`, `/v1/status` and `/v1/current`, and serves
the same object at the additive `GET /v1/sync`:

```json
"sync": {
  "mode": "replica",
  "available": true,
  "source_id": "src-...",
  "generation_id": "g-0000000042-...",
  "sequence": 42,
  "schema_version": 1,
  "snapshot_created_at": "2026-12-03T18:30:00Z",
  "received_at": "2026-12-03T18:31:02Z",
  "age_seconds": 63.4,
  "stale": false,
  "stale_after_seconds": 1800,
  "artifact_count": 0
}
```

The client tolerates both a direct object and a `{"sync": {...}}` wrapper, and
tolerates the endpoint being absent in live mode (`404`/`405`).

### How the frontend interprets it

| Condition | Rendering |
|---|---|
| `sync.available == true`, `sync.stale == false`, age < 120s | `Replicated` / “Recently synchronized”, with the last successful sync time |
| `sync.available == true`, `sync.stale == false`, older | `Replicated`, with the last successful sync time |
| `sync.stale == true` | `Replication stale`; last sync and snapshot-created timestamps |
| `sync.available == false` | `No replication` — no snapshot has been received |
| API unreachable with a warm observatory cache | `Cached view`; still shows the last successful sync, never “running now” |
| No `sync` object (live API) | Existing live/cached rendering is unchanged |

In replica mode `BuildOps` never returns `active: true`. The harness state is
shown as **last known Gochu state** from `gochujang.last_reported_state` /
`last_reported_at` (falling back to the status export or pinned session). A
replicated session with status `running` is rendered as “last reported
running”, not as current activity. `/api/live` exposes the same decision as
`replica`, `replication.{mode,available,stale,received_at,age_seconds,...}` and
always returns `active: false` when it is a replica.

## Authentication and transport

- `Authorization: Bearer <token>` on every API call; the token is server-side
  only, from the `gochujang-api-read-secrets` Secret (`GOCHUJANG_API_TOKEN`).
- Any non-loopback URL requires a token; the observatory exits at startup if one
  is missing. Tokens must be at least 16 characters.
- The client disables redirects, ignores proxy environment variables, and uses a
  fixed base URL. There is no user-supplied URL or proxy endpoint.
- Timeouts: 3s dial/TLS, 5s response headers, 10s total by default. JSON bodies
  are capped at 8 MiB; artifact streams at 50 MiB.
- `GET` only. IDs are validated with
  `^(S|OBS|Q|T|P|REV|SUP|EXP|RUN|EP|ART|N|A)-[a-f0-9]{16}$`.

## Response conventions

Every object has `object`; lists have `object:list`, `resource`, `generated_at`,
`items` and `pagination{limit,offset,total,returned,has_more,order}`. Database
`_json` columns are already parsed into `features`, `params`, `origin`,
`target`, `expected`, `detail`, `manifest`, `result`, `metrics`, `config`,
`budget` and `model_meta`.

The client tolerates additive fields. If a known field is malformed, the record
is marked partially decoded rather than dropped.

## Endpoints used

| Page/surface | API endpoints |
|---|---|
| Home | `/v1/current`; fallback `/v1/status`, `/v1/health`, `/v1/sync` |
| Journal | `/v1/sessions?provenance=real`, `/v1/episodes`, `/v1/notes`, `/v1/questions`, `/v1/observations`, optional `/v1/activity` |
| Session | `/v1/sessions/{id}`, filtered episodes/notes/questions/observations/activity |
| Activity | `/v1/activity`, `/v1/steps/{id}` |
| Investigations | `/v1/threads`, `/v1/questions`, `/v1/sessions` (provenance map) |
| Investigation | `/v1/questions/{id}/thread`, notes/episodes for its session, synthetic probes |
| Field notes | `/v1/observations`, `/v1/sessions` |
| Workshop | `/v1/experiments`, `/v1/experiment-runs`, `/v1/artifacts`, `/v1/predictions`, `/v1/activity?kind=python_run`, `/v1/steps/{id}` |
| Experiment | `/v1/experiments/{id}`, runs, artifacts by manifest |
| Artifact | `/v1/artifacts/{id}`, `/v1/artifacts/{id}/content` |
| Archive | `/v1/memory`, `/v1/memory/search`, `/v1/skills`, `/v1/retrieval-log`, list endpoints |
| Self-model | `/v1/self-model`, `/v1/metrics` |
| Status | `/v1/health`, `/v1/status`, `/v1/metrics`, `/v1/capabilities`, `/v1/sync` |

Home intentionally uses `/v1/current` as the single aggregation rather than
fanning out into every list.

## Provenance and trust

`provenance` is derived by the harness, not by the observatory:

| Value | Meaning | UI label |
|---|---|---|
| `real` | local llama model, not mock/calibration | “Real session” |
| `mock` | trigger/mode mock, or model kind mock | “Mock/plumbing session” |
| `calibration` | `mode=synthetic` or trigger calibration | “Calibration session” |
| `unknown` | no harness evidence | “Provenance unknown” |

`trust` is `harness` (synthetic instrument), `local` (host measurements),
`compute` (sandbox) or `external` (web). Evidence balance is a diagnostic, not a
score.

The observatory never infers “genuine” from research prose. Model-authored
notes, episodes and assistant text are labeled. Episodes tagged
`harness-generated` are fallback records, not model checkpoints. Synthetic
observations carry a calibration notice.

## Cache and offline state machine

Snapshots are normalized JSON, written atomically (0600) to `/var/cache/gochujang`,
never raw upstream payloads, credentials or error bodies. Cache keys are hashed
and include the endpoint and canonical query. A 64 MiB / 500-file LRU bound
applies.

| Resource | TTL | Max stale |
|---|---|---|
| health/status/current/live | 0–10s | 1h |
| metrics | 15s | 1h |
| sync | 15s | 24h |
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
  ├── replica + sync.stale ──► replicated-stale (“last successful sync …”)
  ├── replica + !sync.available ──► no replication
  ├── 503 with a complete body ──► degraded-db (“API reachable, database unavailable”)
  ├── 401/403 ──► auth-error (“API rejected credentials”)
  └── network failure with no snapshot ──► offline
```

Freshness is never presented as live Gochu activity in replica mode. A cached
snapshot that says `running` renders as “last reported running at …; current
state unknown.”

`/v1/health` may return 503 with a complete body. The client decodes it and the
Status page distinguishes database unavailability from API unreachability.

## Artifact proxy

The browser never calls the API directly. `/laboratory/artifacts/{id}/content`
validates the ID, calls `/v1/artifacts/{id}/content`, and:

- forwards `If-None-Match`, preserves `ETag`/`Last-Modified`, returns 304 with no
  body;
- preserves `Content-Length`, no Range;
- inlines only raster images and plain text/JSON/Markdown/CSV/YAML;
- forces HTML/XHTML/SVG/JS/XML/WASM and every unknown type to
  `application/octet-stream` attachment;
- sets `nosniff`, `Content-Security-Policy: default-src 'none'; sandbox`, CORP
  and a private cache policy;
- caps at 50 MiB and streams;
- never uses the artifact `path` for filesystem access. In replica mode the API
  resolves artifacts by content hash from the pinned generation.

Only artifacts admitted by the workstation's deterministic publication policy
and curator appear in a generation. A metadata-only artifact can still occur if
admitted bytes were lost; the API's `file.status`/`file.reason` explain why and
the page never falls back to a path or a newer file.

## Ingestion contract (receiver side)

`gochujang-ingest` implements `../gochujang/docs/SYNC.md` exactly:

- canonical manifest hash and `g-<sequence>-<hash16>` identity;
- `source_id`, sequence ordering, stale/source-mismatch/sequence-conflict rules;
- idempotent begin/upload/commit;
- content-addressed artifacts with dedup;
- per-generation staging and atomic activation (`rename` + `current.json`
  temp→fsync→rename→dir-fsync);
- SQLite `integrity_check`, required tables, schema version and row counts;
- retention: active + 4 predecessors (configurable);
- staging GC after 24h and unreferenced-blob GC.

## Documented gaps

- No canonical findings table; notes/episodes/experiment conclusions are used
  with precise labels.
- No math/TeX fields; KaTeX is deferred.
- The clean-session report is not a canonical record and is not served.
