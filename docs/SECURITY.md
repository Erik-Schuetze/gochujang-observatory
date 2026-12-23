# Security

## Threat model

Assets: the ingest write token; the API read token; canonical research records;
Gochujang-generated artifacts; the cluster namespace; the public site's integrity;
the durable research volume.

Adversaries: a network attacker on the public path; a malicious or compromised
artifact; untrusted model-authored text; a crafted request to the observatory or
the ingestion endpoint; a malicious publisher credential; an accidental
misconfiguration.

Out of scope for v1: remote operational controls (none exist), user accounts on
the observatory (the site is public by explicit decision), and multi-tenant
isolation.

## Boundaries

- Gochu remains on the workstation. The canonical writable SQLite database never
  leaves it; the cluster receives a validated, sanitized snapshot with
  `journal_mode=DELETE`.
- The observatory is a separate process in k3s and talks only to the in-cluster
  read-only `/v1` API. It has no database, workspace mount, SSH, shell,
  scheduler or model calls.
- `gochujang-api` is a replica-only read path. It opens a pinned generation with
  `mode=ro&immutable=1`, mounts `/data` read-only, and can restart independently
  of ingestion.
- `gochujang-ingest` is the only write surface. It is authenticated, rate-limited by
  the ingress path's narrow scope, and cannot modify an active generation.
- The cluster never initiates a connection into `192.0.2.0/24`. NetworkPolicy
  has no LAN egress rule; publication is workstation→Caddy over HTTPS.

## Tokens

- Two independent 32-byte random tokens:
  - `GOCHUJANG_INGEST_TOKEN` (`gochujang-ingest-secrets`) — publisher → ingestion.
  - `GOCHUJANG_API_TOKEN` (`gochujang-api-read-secrets`) — observatory → replica API.
- Neither token is accepted in the other role.
- Tokens live only in Kubernetes Secrets, the process environment, and the
  workstation file `~/.config/gochujang/publish.env` (mode 0600, outside every
  repository). They are never templated, logged, cached, placed in URLs or sent
  to the browser.
- The observatory fails closed if a non-loopback API URL has no token; the
  receiver refuses to start without a token of at least 32 characters.
- Token comparison uses constant-time comparison. Rotation requires updating the
  Secret, restarting the affected Deployment, and updating the workstation file.

## Ingestion validation

`gochujang-ingest` (see `internal/ingest`) enforces, in order:

- bearer authentication on every data endpoint (health exempt for probes);
- bounded bodies: manifest 8 MiB, artifact 100 MiB, generation 1 GiB;
- manifest envelope: format/protocol/format versions, schema versions 1–2,
  RFC 3339 timestamps, `src-` 32-hex source id, positive sequence;
- canonical manifest core (`ensure_ascii=False, sort_keys=True,
  separators=(",",":")` equivalent), recomputed `manifest_sha256` and
  `g-<sequence>-<hash16>`; a mismatch is `422`;
- fixed relative paths (`snapshot/gochujang.db`, `status/status.json`), no user
  path traverses the filesystem; generation ids and artifact addresses are
  regex-validated;
- exact size and SHA-256 of the snapshot, status and every non-missing artifact;
- read-only SQLite validation: `PRAGMA integrity_check == ok`,
  `journal_mode == delete`, required tables (plus schema-v2 tables for v2
  manifests), `schema_migrations max == schema_version`, manifest row counts,
  `PRAGMA foreign_key_check` with no dangling edges;
- no symlinks or irregular files anywhere under a generation; no path escape;
- ordering: stale sequence, source mismatch and sequence conflict are rejected
  with `409`; a same-id replay is idempotent;
- atomic activation: `rename` the fully validated staging directory, then write
  `current.json` via temp → fsync → rename → directory fsync. A failure leaves
  the previous generation active.
- retention: active + 4 predecessors; unreferenced blobs and stale staging are
  collected; the active generation and its referenced blobs are never removed.

Uploads stream to unique temp files, are hashed while written, and are renamed
into place only on success. An interrupted upload leaves no partial blob and
cannot replace an active generation.

## Replica read path

- `gochujang-api` mounts the research volume read-only (`readOnly: true`) and opens
  SQLite with `mode=ro&immutable=1` plus `PRAGMA query_only=ON`.
- A request reads `current.json` once and pins that generation for its lifetime;
  superseded generations are retained long enough that an in-flight request
  cannot observe a mix.
- Artifact resolution is by content hash (`^[a-f0-9]{64}$`); the recorded path is
  metadata only and is never used for filesystem access.
- The API applies the status sanitizer again at serve time as defence in depth.

## Rendering untrusted content (frontend)

- `html/template` auto-escapes all view data.
- Markdown uses goldmark with raw HTML rendered as inert, escaped text, followed
  by a strict bluemonday policy.
- Allowed elements are a small reading set; raw images, iframes, scripts, styles
  and event handlers are removed.
- Links allow `http`, `https`, `mailto` and relative URLs; `javascript:`,
  `data:`, `file:` and protocol-relative links are rejected; external links get
  `nofollow`.
- Model text, tool arguments, stdout/stderr and raw JSON are escaped `<pre>` with
  length caps. They are never executed.
- Only `internal/markdown` may construct `template.HTML`, and only after
  sanitization.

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

The ingestion service sets `nosniff`, `no-store` and `no-referrer` on JSON
responses. No inline scripts/styles/event handlers; fonts and assets are
same-origin. No CDN, analytics or telemetry.

## Artifact handling

- Only `/v1/artifacts/{id}/content` is proxied; caller-supplied paths do not
  exist.
- The replica API resolves the hash inside the pinned generation and refuses
  non-hash names; the observatory never touches the filesystem path.
- The proxy independently inlines only raster PNG/JPEG/GIF/WebP and plain
  text/JSON/Markdown/CSV/YAML; forces HTML/XHTML/SVG/JS/XML/WASM to
  `application/octet-stream` attachment; sets `nosniff`, a sandbox CSP and CORP;
  caps size at 50 MiB; preserves ETag/Last-Modified and returns 304.
- Artifact bytes are not persisted by the observatory.

## Caching

- Snapshots are normalized JSON, atomic temp+rename, mode 0600, under
  `/var/cache/gochujang` (a 64 MiB Longhorn RWO PVC), never on the research volume.
- No tokens, cookies, raw upstream payloads or 4xx/5xx bodies are cached.
- Cache keys are SHA-256 filenames; max 64 MiB / 500 files.
- Cached views are labeled; stale replication and last-known state are never
  presented as current activity.

## Rate limiting and abuse

- Per-IP token bucket for `/api/live` and archive search (60/min, burst 12),
  with `X-Forwarded-For` trusted only because ingress is restricted to the Caddy
  namespace.
- Static assets are immutable and exempt.
- Caddy caps ingestion request bodies at 1.5 GB; the receiver enforces its own
  per-artifact and per-generation limits. The ingest host is not linked from the
  site and is useless without the token.
- Caddy has no rate-limit plugin; a token-authenticated publication path is low
  volume. Static-asset DoS is accepted for this personal site.

## Logging

- Structured logs: method, path (no query), status, bytes, duration, request ID,
  remote address.
- Never tokens, cookies, passwords, request bodies, research text or upstream
  bodies. Ingest logs generation ids, sequences and rejection codes only.
- Internal error details stay in server logs; public errors are generic and
  include a request ID.

## Kubernetes

- Namespace PSA `restricted`, version `latest`, enforced.
- All workloads: `runAsNonRoot`/UID 65532, `seccompProfile: RuntimeDefault`,
  `allowPrivilegeEscalation: false`, `readOnlyRootFilesystem: true`, drop ALL
  capabilities, no mounted service-account token.
- Default-deny NetworkPolicy; ingress only from Caddy (observatory and ingest)
  and the node CIDR for probes; egress only DNS and observatory→API. No LAN
  egress.
- Resource requests/limits for all three Deployments; single replicas.
- `imagePullSecrets: ghcr-secret` for the private API image; images pinned by
  digest.
- No Ingress, no cert-manager, no new MetalLB address.
- Both PVCs carry `Prune=false,Delete=false`.

## Public exposure

`gochujang.erik-schuetze.dev` is public by explicit user authorization. The site is
read-only, sanitized and has no controls. `gochujang-ingest.erik-schuetze.dev` is a
token-authenticated write surface with no browser UI; it is not linked from the
site. If privacy is desired later, add Caddy `basic_auth` to the observatory or
an app login as a separate, reviewed change; do not weaken the read-only
boundary.

## Supply chain

- Vendored Go modules and `go.sum`. `modernc.org/sqlite` is pure Go, so the
  receiver image stays static and distroless.
- CI runs `gofmt`, `go vet`, `go test -race`, a boundary check that keeps the
  frontend free of `database/sql`/`os/exec`/SSH, and builds both images.
- Images are pinned by digest in homecluster.

## Verification

```sh
go test -race ./...
scripts/verify-headers.sh http://127.0.0.1:8090
# Sentinel: grep rendered HTML/JS/logs for either token; expect no matches.
```
