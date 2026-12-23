# Verification record

Date: 2026-12-03. Gochujang API 0.1.0, schema 1, real research data.

## Build and tests

```sh
gofmt -l cmd internal web          # no output
go vet -mod=vendor ./...           # pass
go test -mod=vendor -race ./...    # pass
```

CI (`Erik-Schuetze/gochujang-observatory`):

- PR #1 tests passed (`47164807261`); merged to main as `b92027c`.
- Main push `47165311368`: test, frontend image and ingest image all passed.
- Tag `v0.2.0-ingest.1` (`a1d72ad`, branch `gochujang-ingest-fix`) rebuilt both
  images after the stale-ordering fix (`47166051680`, pass).

The frontend boundary check keeps `database/sql`, `os/exec`, SSH and
`go-sqlite3` out of `cmd/observatory` and the web/config/gochujang packages. The
receiver intentionally uses `modernc.org/sqlite` (pure Go).

## Ingestion unit tests (`internal/ingest`)

Covered:

- canonical JSON matches the publisher's `json.dumps(ensure_ascii=False,
  sort_keys=True, separators=(",",":"))` form, including nested sort and
  non-ASCII text;
- manifest identity, and rejection of a bad checksum, malformed JSON and an
  unsupported protocol version;
- malformed manifests, wrong size, wrong artifact checksum;
- path traversal rejection (generation ids and artifact digests are
  regex-validated) and symlink rejection on commit (`unsafe_path`);
- stale sequence, source mismatch and sequence conflict;
- retained-but-superseded replay returns `409 stale_generation` (regression);
- idempotent begin/commit, duplicate snapshot upload to an active generation
  (content unchanged), interrupted upload leaves no partial file;
- failed commit (non-SQLite snapshot) leaves `current.json` untouched;
- retention (active + N predecessors) and unreferenced-blob GC;
- health/status endpoints and unauthenticated health probe.

## Real-data end-to-end (local, no mocks)

Ran the real publisher (`bin/gochujang-publish`) against the real canonical database
with the real replica API (`bin/gochujang-api --mode replica`) and the actual
observatory binary.

Real snapshot: 3 sessions, 77 steps, 39 observations, 1 question, 3 episodes,
2 notes, 4 retrieval-log rows, 0 artifacts; source `src-a3681e…`, schema 1.

1. `gochujang-publish` → local `gochujang-ingest`:
   - begin, snapshot, status, commit all `200`;
   - generation `g-0000000001-132209a3d6d0e007` activated, sequence 1.
2. Replica API on the receiver's `/data`:
   - `/v1/health` `mode=replica`, `gochujang.state=unknown`,
     `last_reported_state=token_budget`, `sync.available=true`, `stale=false`;
   - `/v1/sync` and `/v1/current` serve the real counts;
   - `current.session.current == false`.
3. Observatory:
   - `/`, `/sessions`, `/notes`, `/questions`, a question
     `Q-34b113faab99b166`, `/observations`, `/artifacts`, `/archive`,
     `/status`, `/activity`, `/about` all `200`;
   - legacy `/journal`, `/investigations`, `/laboratory` and `/self-model`
     redirect to their replacements;
   - banner `Data synced` plus a separate `Gochu last active` line with
     “Last known Gochu state: token budget reached”;
   - no “Gochu is thinking / working” and `active:false` in `/api/live`;
   - `/api/live` carries `replica:true` and the replication object.
4. Newer snapshots: sequence 2 and 3 activated; `current.json` moved to
   sequence 3; the previous generations are `superseded` and retained.
5. Stale replay: posting the retained sequence-1 manifest returns
   `409 stale_generation` with `current_sequence:3` and
   `current_generation_id`. The active generation is untouched.
6. Malformed manifest → `400 malformed_manifest`.
7. Missing bearer token → `401 unauthorized`.
8. API outage: with a warm cache the site shows `Cached view`, the last
   successful sync, and no current-activity claim. Restarting the API returns
   the site to `Replicated` without restarting the observatory.
9. Receiver restart: state and `current.json` reload; sequence 3 remains active
   and the stale replay still returns `409`.

## Container and CI

- Frontend: `ghcr.io/erik-schuetze/gochujang-observatory:0.2.0-ingest.1@sha256:408a735cb475b97d7cfa5b3661a618b4d96cb7bc419d235c96a221a664486450`
- Receiver: `ghcr.io/erik-schuetze/gochujang-ingest:0.2.0-ingest.1@sha256:2dfa3e7d18fc7c48ec29f48170aae882ec0a51ae002809ed0ed1d7d86b366a0b`
- Both built for `linux/amd64` by `docker/build-push-action` from the tag
  commit. The receiver image is distroless/static and nonroot.

## Cluster deployment (2026-12-03)

- `../homecluster` PR #32 merged as `5eb37f3`; follow-up PR #33 (Caddy upstream
  port `80`) merged. Argo Application `gochujang-observatory` is `Synced/Healthy`.
- Running images (verified via `imageID`):
  - observatory `ghcr.io/erik-schuetze/gochujang-observatory:0.2.0-ingest.1@sha256:408a735c…`
  - ingest `ghcr.io/erik-schuetze/gochujang-ingest:0.2.0-ingest.1@sha256:2dfa3e7d…`
  - API `ghcr.io/erik-schuetze/gochujang-api:sha-6aec80d1e3db@sha256:5aa2bbbf10c78940acf29dcdede14292f9c1f8f9b3a4357379680c3e452df725`
- `gochujang-research` is a Longhorn RWX PVC (Bound) with the share-manager pod
  running; `gochujang-ingest`, `gochujang-api` and `gochujang-observatory` are all 1/1.
- Secrets: `gochujang-ingest-secrets`, `gochujang-api-read-secrets`, and a copy of
  `ghcr-secret`. Publisher credentials: `~/.config/gochujang/publish.env` (0600).
- Caddy was rolling-restarted twice, one replica at a time (ConfigMap is
  `subPath`); both replicas load `gochujang.…:80` and `gochujang-ingest.…:8092`, and
  `caddy validate` passes. Existing sites remain 200 (`werwoelfe` 302 as
  designed).
- DDNS created both `gochujang` and `gochujang-ingest` A records. Both hosts present a
  production Let's Encrypt certificate (issuer `YE2`); an explicit-SNI request
  to `192.0.2.90:443` for `gochujang-ingest` returns 200 with TLS verification.
- Real publication through the public endpoint: active generation
  `g-0000000011-d0bfd3db609ec485`, sequence 11; `g10`–`g7` are superseded and
  retained (active + 4). `current.json` contains `generation_id`,
  `received_at`, `activated_at` and the generation/snapshot/status paths.
- Site: `https://gochujang.erik-schuetze.dev/` 200 and `Replicated`, last successful
  sync shown, last known Gochu state “token budget reached”, `active:false`.
- Rejection matrix against the live endpoint: duplicate active g11 → 200
  `duplicate:true`; retained stale g7 → 409 `stale_generation` with
  `current_sequence:11`; malformed → 400; missing/wrong token → 401.
- Restarts: API, ingest and observatory Deployments were each restarted; the
  active generation remained and the site recovered. Full pod replacement also
  preserved it (durable volume).
- NetworkPolicy: a pod in `default` cannot reach the observatory, API or
  ingest Services. PSA `restricted` rejects a privileged pod.

### Replica pin fix (verified)

The first API image cached its pinned generation on the HTTP handler instance.
Because the server uses HTTP/1.1 keep-alive, that instance spans several
requests, so a reused connection kept serving the previously pinned generation
until it closed (up to ~30s).

`ghcr.io/erik-schuetze/gochujang-api:sha-6aec80d1e3db@sha256:5aa2bbbf…` resets the
replica pin at the start of every request (one pin for all lookups within that
request). Verified end-to-end with a single persistent HTTP connection:

```text
before:  /v1/sync -> g-0000000009-51b7e60e7e832b9f (sequence 9)
publish:              g-0000000010-58e2662c6b84c273 (sequence 10)
after:   /v1/sync -> g-0000000010-58e2662c6b84c273 (sequence 10), age 0.067s
same socket: yes
```

A second independent run saw sequence 10 → 11 on one socket. The site now
reflects a new generation on the next request cycle; the observatory's own 15s
sync cache is the only bounded delay.

## Follow-ups

- None for the replication path. Optional future work: KaTeX and richer
  artifact fixtures.
