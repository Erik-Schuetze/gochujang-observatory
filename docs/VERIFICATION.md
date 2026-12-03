# Verification record

Date: 2026-12-03. Gochu API 0.1.0, schema 1, real research data.

## Build and tests

```sh
gofmt -l cmd internal web          # no output
go vet -mod=vendor ./...           # pass
go test -mod=vendor -race ./...    # pass
```

CI (`Erik-Schuetze/gochujang-observatory`):

- PR #1 tests passed (`47164807261`); merged to main as `b92027c`.
- Main push `47165311368`: test, frontend image and ingest image all passed.
- Tag `v0.2.0-ingest.1` (`a1d72ad`, branch `gochu-ingest-fix`) rebuilt both
  images after the stale-ordering fix (`47166051680`, pass).

The frontend boundary check keeps `database/sql`, `os/exec`, SSH and
`go-sqlite3` out of `cmd/observatory` and the web/config/gochu packages. The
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

Ran the real publisher (`bin/gochu-publish`) against the real canonical database
with the real replica API (`bin/gochu-api --mode replica`) and the actual
observatory binary.

Real snapshot: 3 sessions, 77 steps, 39 observations, 1 question, 3 episodes,
2 notes, 4 retrieval-log rows, 0 artifacts; source `src-a3681e…`, schema 1.

1. `gochu-publish` → local `gochu-ingest`:
   - begin, snapshot, status, commit all `200`;
   - generation `g-0000000001-132209a3d6d0e007` activated, sequence 1.
2. Replica API on the receiver's `/data`:
   - `/v1/health` `mode=replica`, `gochu.state=unknown`,
     `last_reported_state=token_budget`, `sync.available=true`, `stale=false`;
   - `/v1/sync` and `/v1/current` serve the real counts;
   - `current.session.current == false`.
3. Observatory:
   - `/`, `/journal`, `/investigations`, the real investigation
     `Q-34b113faab99b166`, `/observations`, `/laboratory`, `/archive`,
     `/self-model`, `/status`, `/activity`, `/about`, `/atlas` all `200`;
   - banner `Replicated` + `Recently synchronized`, “Last successful sync …
     (2026-12-03 17:42 UTC)”, “Last known Gochu state: token budget reached”;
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
- Receiver: `ghcr.io/erik-schuetze/gochu-ingest:0.2.0-ingest.1@sha256:2dfa3e7d18fc7c48ec29f48170aae882ec0a51ae002809ed0ed1d7d86b366a0b`
- Both built for `linux/amd64` by `docker/build-push-action` from the tag
  commit. The receiver image is distroless/static and nonroot.

## Deployment preparation

- `../homecluster` branch `gochu-observatory` (PR #32) adds the namespace
  resources: Longhorn RWX `gochu-research`, `gochu-ingest`, `gochu-api`,
  updated observatory, ConfigMaps, Services, default-deny NetworkPolicies,
  Caddy vhost and `gochu-ingest` DNS record.
- `kubectl apply --dry-run=server -f gochu-observatory/` passes for every
  resource, including PSA `restricted`.
- `caddy validate --adapter caddyfile` inside a running Caddy pod accepts the
  new Caddyfile, including `request_body max_size 1500MB` and the ingest
  transport timeouts.
- Secrets created manually in `gochu-observatory`:
  `gochu-ingest-secrets`, `gochu-api-read-secrets`, and a copy of
  `ghcr-secret`. Publisher credentials live at
  `~/.config/gochu/publish.env` (mode 0600).
- **Blocked:** the private `ghcr.io/erik-schuetze/gochu-api` image is not yet
  published; `api.yaml` still contains `__API_IMAGE__`. The permanent
  homecluster merge/deploy waits for that digest and explicit owner approval.

## Follow-ups

- Replace `__API_IMAGE__` with the relayed digest, re-run the server dry-run,
  merge PR #32, restart Caddy one replica at a time, refresh DDNS, then run the
  in-cluster end-to-end checklist in `DEPLOYMENT.md`.
- Merge `gochu-ingest-fix` to main so the source on main matches the deployed
  image (the tag build contains the stale-ordering fix).
