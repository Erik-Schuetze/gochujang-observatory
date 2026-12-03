# Verification record

Date: 2026-12-03. Gochu API verified at `0.1.0`, schema 1, with 2 real sessions and 39 observations.

## Build and tests

```sh
gofmt -l cmd internal web          # no output
go vet ./...                       # pass
go test ./...                      # pass
go test -race ./...                # pass
go build ./...                     # pass
```

Coverage includes:

- Markdown/XSS: raw HTML inert, scripts/handlers/`javascript:`/`data:` rejected, safe links preserved, GFM tables, chroma code, footnotes, snippet marking, real episode summary.
- API client: bearer header, fixed paths, JSON decode, 401 mapping, 503 health body, no redirect following, ID validation, offline classification, query construction.
- Cache: live → fresh TTL, stale-while-error, no-cache error, stats.
- Config: loopback defaults, non-loopback token requirement, bad scheme/path/credentials rejection.
- Web: freshness and operational states (active/idle/stale/unreachable), probe points, artifact content-type safety, content-length parsing, text helpers, template parsing and empty Home rendering.
- Chart: SVG output, session markers, empty input.

## Contrast

```sh
python3 scripts/contrast.py
```

All body/metadata/accent pairs pass WCAG AA in both themes:

| Pair | Light | Dark |
|---|---|---|
| ink / paper | 14.07:1 | 14.28:1 |
| muted / paper | 5.75:1 | 8.30:1 |
| faint / paper | 4.87:1 | 6.09:1 |
| accent / paper | 6.04:1 | 5.68:1 |
| accent / raised | 6.41:1 | 5.22:1 |
| moss-ink / paper | 5.26:1 | 6.85:1 |

`#747D69` moss is used only as a decorative/large accent in light mode.

## Real-data rendering

Ran a second Gochu API instance on loopback (`--port 8092`) and the observatory at `:8090`. Every route returned 200 with no template errors or `<no value>`:

`/`, `/journal`, `/investigations`, `/investigations/Q-34…`, `/observations`, `/observations/OBS-…`, `/laboratory`, `/archive`, `/self-model`, `/status`, `/activity`, `/activity/29`, `/activity/26`, `/episodes/EP-…` (both), `/notes/N-…` (both), `/sessions/S-…` (both), `/about`, `/atlas`.

Verified against the real record:

- Home centerpiece: the formal question `Q-34b113faab99b166`; the synthetic calibration notice; latest developments including the incomplete second session, the self-correction note, the first episode and the question.
- Journal: 10 entries assembled from 2 sessions, 2 episodes, 2 notes, 1 question and 3 observation batches (13 synthetic probes, 22 synthetic probes, 4 local measurements).
- Investigation: 5 cited origin observations, 0 theories/predictions/experiments, session record, model-authored next step, full-width probe figure.
- Field Notes: 39 observations, trust split 35 harness / 4 local, filters, probe figure with both sessions.
- Laboratory: 0 experiments/predictions/artifacts, 1 ad hoc `python_run` (step 29) with stdout and collapsible code; explicit “not a frozen experiment.”
- Archive: memory counts, recent notes, retrieval log, empty skills, self-model unavailable.
- Self-model: “Not yet measured” with the API’s reason.
- Status: live API, DB ok, status export age/stale, counts/budgets, cache stats, reported (not live) model metadata.

## Offline / reconnect

Stopped the local API while the observatory had a warm cache:

- Home showed `Cached view`, `Connection lost`, “Last reported token budget reached · 2026-12-03 16:28 UTC,” and no `Live` label.
- `/api/live` returned `state: unreachable`, `source: cached`, `upstream_ok: false`, `error_class: cached`.
- Journal showed `Cached view` and the last-success time.
- No cached `running` state was presented as current.

Restarted the API; the next requests returned `source: live`, `upstream_ok: true`, and the cache banner disappeared. A cold-cache offline run shows the explicit “unavailable, not absent” warnings rather than empty-state falsehoods.

## Security checks

- CSP and companion headers on HTML/JSON responses (`scripts/verify-headers.sh`).
- No cookie is set; no login exists; no write route exists.
- Token is server-side only; the rendered HTML/JS does not contain it.
- Raw HTML in notes is rendered as inert escaped text; Markdown sanitized again.
- Artifact proxy unit tests cover forced attachment for HTML/SVG/JS/XML, inline raster/text, ETag/304 and size parsing. No real artifacts exist, so the production artifact list correctly returns empty.

## Screenshots

Captured with Chromium 154 at 1440× and 390×, light and dark:

`home`, `home-dark`, `journal`, `investigation`, `observations`, `laboratory`, `status`, `mobile`, `mobile-dark`, `mobile-journal`.

Reviewed for hierarchy, whitespace, nav wrapping, readable measure, chart legibility, dark contrast, mobile reflow, stale/cached labels and empty states. Iterations fixed tagline truncation, a too-heavy figure shadow, note-title duplication, observation batch grouping, an overlapping chart label and the live-notice visibility bug.

## Container and CI

- GitHub Actions run `47158308699` passed: format, vet, `go test -mod=vendor -race`, boundary check, and image build/push.
- Image: `ghcr.io/erik-schuetze/gochujang-observatory:sha-578b384@sha256:c443611a6f335d2880ef34a121c6db9bf0c6fad229e6abacddc69d7a26df51e5`.
- Anonymous GHCR pull was verified with a registry token (HTTP 200 for the manifest).
- Vendored build and Dockerfile are committed.

## Deployment preparation

- homecluster PR **#32** adds the namespace, cache PVC, ConfigMap, Deployment, Service, default-deny NetworkPolicy, Argo Application, Caddy vhost and `gochu` DNS record.
- `kubectl apply --dry-run=server -f gochu-observatory/` passes; the Argo Application dry-run passes.
- The `gochu-observatory` namespace and the manual API-token Secret were pre-created for validation. No observatory Deployment, Service or pod is running.
- The PR is intentionally open for owner review; deployment, Caddy restart, DNS/TLS verification and the public offline-state check remain pending.
- Live cluster data cannot be verified until the cluster→workstation network follow-up.

## Known limitations

- No experiments/artifacts/predictions/theories/skills/self-model data exists; empty states are intentional.
- Atlas and KaTeX are deferred.
- No real artifact content was available for an end-to-end proxy test.
- The cluster/workstation route is unresolved by decision; the application and NetworkPolicy are ready for it.
