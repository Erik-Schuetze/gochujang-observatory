# Deployment

The observatory is a standalone Go application deployed to the existing k3s cluster through the homecluster GitOps repository. It is not installed on the workstation and does not share Gochu's filesystem.

## Current status (2026-12-03)

- Image published: `ghcr.io/erik-schuetze/gochujang-observatory:sha-578b384@sha256:c443611a6f335d2880ef34a121c6db9bf0c6fad229e6abacddc69d7a26df51e5` (anonymous pull verified).
- homecluster PR **#32** is open and validated with `kubectl apply --dry-run=server`; it was intentionally **not merged** per the owner's instruction. No observatory workload is running.
- The `gochu-observatory` namespace and the manual API-token Secret were pre-created during validation. The namespace is empty; no Deployment/Service exists until the PR is merged.
- To deploy, merge the PR, create/confirm the Secret, wait for Argo sync, rolling-restart Caddy, and verify DNS/TLS. The site will initially show the honest unreachable state because the cluster→workstation route is still a follow-up.

## Topology

```text
Internet
  └─ gochu.erik-schuetze.dev (Caddy, 192.168.10.90, Let's Encrypt)
       └─ Service gochu-observatory.gochu-observatory.svc:80
            └─ Pod :8090 (server-rendered HTML, cache, artifact proxy)
                 ├─ PVC /var/cache/gochu (64 MiB Longhorn, normalized snapshots)
                 └─ egress 192.168.1.76:8091 (Gochu API, bearer token)
```

No Ingress, cert-manager, MetalLB address, Redis, database or service account token is added. The app has no write path.

## Image

- Repository: `github.com/Erik-Schuetze/gochujang-observatory`
- Image: `ghcr.io/erik-schuetze/gochujang-observatory`
- Build: `.github/workflows/build.yml` — format, vet, `go test -race`, then multi-arch (linux/amd64) `docker/build-push-action`, tags `sha-<short>`/semver/branch.
- Dockerfile: `golang:1.27-bookworm` build with vendored modules → `gcr.io/distroless/static-debian12:nonroot`, `CGO_ENABLED=0`, `-trimpath`, version/commit ldflags.
- Pin the digest in homecluster:
  ```yaml
  image: ghcr.io/erik-schuetze/gochujang-observatory:sha-<short>@sha256:<digest>
  ```
- Make the GHCR package public (the image contains no secrets), or copy the existing `ghcr-secret` dockerconfig Secret into the namespace.

### CI auth prerequisite

The local `gh` token currently lacks the `workflow` scope:

```sh
gh auth refresh -h github.com -s workflow
```

Without this, pushing `.github/workflows/build.yml` is rejected. The workflow's `GITHUB_TOKEN` with `packages: write` publishes to GHCR; a separate `write:packages` token is only needed for a local push (there is no local Docker).

## homecluster changes (additive)

Create `../homecluster/gochu-observatory/`:

| File | Purpose |
|---|---|
| `namespace.yaml` | `gochu-observatory`; PSA enforce/audit/warn `restricted` |
| `pvc.yaml` | 64 MiB Longhorn RWO cache; `Prune=false`/`Delete=false` |
| `configmap.yaml` | `GOCHU_API_URL=http://192.168.1.76:8091/v1`, timeouts, cache, public URL, log level |
| `deployment.yaml` | 1 replica, `Recreate`, nonroot/read-only/restricted, PVC + tmp, probes `/healthz` |
| `service.yaml` | ClusterIP 80 → 8090 |
| `networkpolicy.yaml` | default-deny; ingress from `web` (Caddy) and node CIDR for probes; egress DNS + `192.168.1.76/32:8091` |
| `README.md` | Secret creation, verification, rollback and network follow-up |

Add `../homecluster/argocd-apps/gochu-observatory.yaml` with `path: gochu-observatory`, destination namespace `gochu-observatory`, automated sync with prune/selfHeal, `CreateNamespace=true`.

Add the Caddy vhost to `../homecluster/web/caddy/configmap.yaml`:

```caddyfile
gochu.erik-schuetze.dev {
    encode zstd gzip
    reverse_proxy gochu-observatory.gochu-observatory.svc.cluster.local:8090
}
```

The Caddyfile is mounted with `subPath`, so Argo does not restart Caddy for ConfigMap changes. After merging:

```sh
kubectl -n web rollout restart deployment/caddy
kubectl -n web rollout status deployment/caddy
kubectl -n web get pods -l app=caddy -o name
# Inspect /etc/caddy/Caddyfile in both pods; confirm existing sites still work.
```

Add the `gochu` A record (TTL 4000) to `../homecluster/hetzner-ddns/configmap.yaml`, restart the controller, and verify:

```sh
dig +short gochu.erik-schuetze.dev
```

## Secret (manual, never in Git)

```sh
kubectl -n gochu-observatory create secret generic gochu-observatory-secrets \
  --from-literal=GOCHU_API_TOKEN='<token>'
```

Use the token the API will run with (fresh 32-byte token recommended). The local verification token is development-only. The app fails closed if the URL is non-loopback and the token is missing.

## Deployment order

1. Create the Secret (or immediately after the namespace exists) so the pod does not run unconfigured.
2. Validate manifests: `kubectl apply --dry-run=server -f ../homecluster/gochu-observatory/`.
3. Merge the app manifests / Argo Application; wait for the pod to become Ready.
4. Port-forward and verify `/healthz`, `/`, security headers, and the honest offline state.
5. Merge the Caddy vhost; rolling-restart Caddy; verify both replicas.
6. Add/refresh DNS; verify the certificate and public pages.
7. Run the verification checklist.

Because pods cannot currently reach `192.168.1.76`, the expected deployed state is:

> Cached view / Gochu unreachable — the observatory has not yet received a research record.

That is a correct, honest state, not a deployment failure. The app becomes live after the network follow-up.

## Network follow-up (not performed here)

On the workstation:

```sh
./bin/gochu-api --host 0.0.0.0 --port 8091 \
  --allow-network 192.168.10.0/24
```

- Generate/choose a token (`--init-token` or `GOCHU_API_TOKEN`); run as the Gochu user because `state/` is `0700`.
- Restrict the host firewall to the cluster egress CIDR on port 8091 only.
- Prefer WireGuard/TLS if traffic leaves a trusted LAN. Do not expose the API publicly.

On the UniFi gateway: allow `192.168.10.0/24` → `192.168.1.76:8091` only (or use a reverse tunnel and update `GOCHU_API_URL`/NetworkPolicy). Verify from a pod in `web`:

```sh
kubectl -n web exec deploy/caddy -- sh -c \
  'nc -zv -w 3 192.168.1.76 8091'
```

Then reload the public site; the Home live poll should move from `unreachable` to `live`/`idle` and the cached banner should disappear on the next successful fetch.

## Verification

```sh
kubectl -n argocd get application gochu-observatory
kubectl -n gochu-observatory get deploy,pod,svc,pvc,netpol
kubectl -n gochu-observatory rollout status deployment/gochu-observatory
kubectl -n gochu-observatory logs deploy/gochu-observatory --tail=100
kubectl -n gochu-observatory port-forward pod/<pod> 8090:8090
curl -i http://127.0.0.1:8090/healthz
curl -I https://gochu.erik-schuetze.dev/
```

- PSA: a server-side dry-run of a privileged pod in the namespace must be rejected.
- NetworkPolicy: a pod outside `web` must not reach 8090; a pod labeled `app=caddy` in `web` must; egress to a non-API host must fail.
- Headers: CSP, HSTS (behind TLS), `nosniff`, `Referrer-Policy`, no `Set-Cookie`.
- TLS: valid Let's Encrypt certificate; existing Caddy sites unaffected.
- Offline: stop the API or point at a closed port; verify `Cached view`/`unreachable`, last-success time, no “running now”; restore and verify recovery.
- Image: `kubectl get pod -o jsonpath='{.status.containerStatuses[0].imageID}'` matches the pinned digest.

## Rollback

- Revert the homecluster commit; Argo re-syncs.
- The cache PVC is preserved by `Prune=false`/`Delete=false`.
- Revert the Caddy ConfigMap and rollout-restart both replicas.
- Image rollback is a manifest digest edit, not a retag.

## Troubleshooting

| Symptom | Check |
|---|---|
| Pod not Ready | Logs; `/healthz` does not depend on Gochu, so readiness should not fail on upstream outages. PVC permissions/`fsGroup`. |
| Empty rendered page | `kubectl logs` for template errors; check `GOCHU_API_URL`/token. |
| “Connection lost” forever | Expected until the network follow-up; verify from `web` with `nc`/`curl`. |
| 502 from Caddy | Service port/name; pod readiness; Caddyfile loaded in both replicas. |
| 403 from Gochu API | `allowed_networks`/firewall source CIDR; token. |
| 503 “database unavailable” | Gochu API is reachable but its DB is unreadable; this is distinct from offline. |

## Image digest

```text
ghcr.io/erik-schuetze/gochujang-observatory:sha-578b384@sha256:c443611a6f335d2880ef34a121c6db9bf0c6fad229e6abacddc69d7a26df51e5
```

The workflow reports the digest in its summary; the same value is pinned in `homecluster/gochu-observatory/deployment.yaml`.
