# Deployment

The observatory, the ingestion receiver and Gochu's portable API are three
workloads in the existing `gochu-observatory` namespace, deployed through the
homecluster GitOps repository (`Erik-Schuetze/homecluster`, Argo Application
`gochu-observatory`). The canonical writable database stays on the workstation;
the cluster receives only validated, immutable generations.

## Topology

```text
Internet
  ├─ gochu.erik-schuetze.dev ───────► Caddy ─► observatory:8090
  └─ gochu-ingest.erik-schuetze.dev ► Caddy ─► gochu-ingest:8092
                                                   │ RW
                                            Longhorn RWX /data
                                                   │ RO
                                              gochu-api:8091
                                                   ▲
                                            gochu-observatory

workstation (LAN) ── HTTPS 443 ──► 192.168.10.90 (Caddy, Let's Encrypt)
```

The observatory no longer reaches the workstation. `gochu-api` is in-cluster
and replica-only. There is no LAN egress policy and no route from the cluster
into `192.168.1.0/24`.

## Images

| Image | Built by | Notes |
|---|---|---|
| `ghcr.io/erik-schuetze/gochujang-observatory` | this repo, CI job `build` | server-rendered frontend |
| `ghcr.io/erik-schuetze/gochu-ingest` | this repo, CI job `build-ingest` (`Dockerfile.ingest`) | receiver |
| `ghcr.io/erik-schuetze/gochu-api` | Gochu repo CI | private; pinned by digest; `ghcr-secret` required |

All three are pinned by digest in `homecluster/gochu-observatory/`. The
observatory image has no database or SQLite dependency; a CI boundary check
enforces that. `gochu-ingest` uses `modernc.org/sqlite` (pure Go, static,
distroless-compatible).

## Storage decision (Longhorn RWX)

One `gochu-research` PV (Longhorn, RWX, 20 GiB, 3 replicas, daily backup) is:

- mounted **read-write** by the single-replica `gochu-ingest` Deployment;
- mounted **read-only** by `gochu-api`, which opens a pinned generation with
  `mode=ro&immutable=1`;
- never mounted by the observatory (it has a separate 64 MiB RWO cache).

Why RWX and separate Deployments:

- The API must restart independently of ingestion (verification #5).
- A single writer means no shared-write semantics; the data is immutable after
  activation, and activation is a `rename` of a complete directory plus an
  atomic `current.json` replacement.
- A single Pod with two containers would couple restarts; separate RWO volumes
  cannot be attached on different nodes simultaneously.
- Staging shares the same filesystem because activation is a cross-directory
  rename. It is GC'd after 24h; a separate staging PVC would break atomicity.

The API never gets a writable SQLite database. The only writable database is
Gochu's own on the workstation.

### Backup and recovery

The StorageClass carries `backupTargetName: default` and
`backup-all-daily` retains 5 backups. Restore with the Longhorn backup flow into
a new claim named `gochu-research` (stop the Deployments first), then start
`gochu-api`; it follows `current.json`. If the restored generation is older
than the publisher's sequence, the next publication is rejected as stale until
the publisher is reconciled, or a fresh sequence is published after an operator
decision. `current.json` plus `generations/<id>/` is the whole active state.

## Secrets (manual, never in Git)

In `gochu-observatory`:

| Secret | Key | Used by |
|---|---|---|
| `gochu-ingest-secrets` | `GOCHU_INGEST_TOKEN` | ingest Deployment; workstation publisher |
| `gochu-api-read-secrets` | `GOCHU_API_TOKEN` | gochu-api and observatory |
| `ghcr-secret` | `.dockerconfigjson` | private API image pull |

Create them as shown in `../homecluster/gochu-observatory/README.md`. The two
tokens are independent 32-byte random values. The publisher reads
`~/.config/gochu/publish.env` (mode 0600), which contains
`GOCHU_PUBLISH_URL`, `GOCHU_PUBLISH_CONNECT_ADDR=192.168.10.90:443` and
`GOCHU_INGEST_TOKEN`. Never put that file in a repository.

## Deployment order

1. Create the three Secrets and copy `ghcr-secret`.
2. Validate: `kubectl apply --dry-run=server -f gochu-observatory/`.
3. Merge the homecluster change; Argo syncs the namespace, PVCs, ConfigMaps,
   Deployments, Services, NetworkPolicies and the observatory. The Caddy and
   DDNS ConfigMaps are updated by Argo but do not take effect in running pods.
4. Wait for `gochu-research` to bind and all three Deployments to become Ready.
5. Rolling-restart Caddy **one replica at a time** (the Caddyfile is mounted
   with `subPath` and read at startup). Verify all existing sites after each.
6. Restart `hetzner-ddns` (or wait for its refresh) so the `gochu-ingest` A
   record is created. Verify DNS.
7. Verify the TLS certificate with explicit SNI against the LoadBalancer:
   ```sh
   curl -v --resolve gochu-ingest.erik-schuetze.dev:443:192.168.10.90 \
     https://gochu-ingest.erik-schuetze.dev/v1/ingest/health
   ```
8. Publish from the workstation; confirm ingestion, activation and the
   observatory's replicated banner.

## Caddy

`web/caddy/configmap.yaml` adds:

```caddyfile
gochu-ingest.erik-schuetze.dev {
    encode zstd gzip
    request_body { max_size 1.5GB }
    reverse_proxy gochu-ingest.gochu-observatory.svc.cluster.local:8092 {
        transport http {
            dial_timeout 5s
            read_timeout 10m
            write_timeout 10m
        }
    }
}
```

The body cap is defence in depth; the receiver enforces 100 MiB per artifact
and 1 GiB per generation. TLS is terminated by Caddy; the receiver speaks plain
HTTP only on the cluster network.

## Network and firewall

- Workstation → `192.168.10.90:443/TCP` is the only publication path. In the
  verified topology LAN→DMZ is already permitted, so no UniFi change is needed.
  If blocked, add exactly that rule. Never add DMZ→LAN.
- The publisher uses `GOCHU_PUBLISH_CONNECT_ADDR=192.168.10.90:443` to connect
  directly while still verifying the certificate for
  `gochu-ingest.erik-schuetze.dev`. Public-DNS hairpin from the LAN may not
  complete TLS, which is why the direct connect address exists.
- Kubernetes NetworkPolicies deny all traffic by default. Allowed flows:
  Caddy→observatory:8090, Caddy→ingest:8092, observatory→api:8091, DNS, and
  node-CIDR probes. There is no external egress.

## Verification

```sh
kubectl -n argocd get application gochu-observatory
kubectl -n gochu-observatory get deploy,pod,svc,pvc,netpol
kubectl -n gochu-observatory rollout status deploy/gochu-ingest
kubectl -n gochu-observatory rollout status deploy/gochu-api
kubectl -n gochu-observatory rollout status deploy/gochu-observatory
curl -fsS https://gochu-ingest.erik-schuetze.dev/v1/ingest/health
curl -fsS https://gochu.erik-schuetze.dev/healthz
```

End-to-end checks with real data are recorded in `VERIFICATION.md`:

- authenticated publication succeeds and activates atomically;
- the observatory shows the replicated record with a last-sync timestamp;
- the site remains browsable with the workstation and its local API stopped;
- `gochu-api` restarts independently while the observatory stays up;
- malformed, stale, duplicate, interrupted and unauthorized uploads are
  rejected without changing the active generation;
- a newer snapshot activates; freshness/offline indicators are accurate;
- data survives pod restarts (durable volume).

## Rollback

- Revert the homecluster commit; Argo re-syncs. Both PVCs are
  `Prune=false,Delete=false`.
- Revert the Caddy ConfigMap and rolling-restart both replicas one at a time.
- Image rollback is a digest edit, not a retag.
- Do not delete `gochu-research` if the cluster holds the only recent
  publication; republish from the workstation first.

## Troubleshooting

| Symptom | Check |
|---|---|
| `gochu-api` Pending | Longhorn RWX share-manager pod; PVC bound; node readiness. |
| API 401 in observatory | `gochu-api-read-secrets` matches the API's `GOCHU_API_TOKEN`. |
| Publisher 401 | `gochu-ingest-secrets` matches `~/.config/gochu/publish.env`. |
| Publisher 409 | Stale sequence or source mismatch; inspect `GET /v1/ingest/status`. |
| Publisher 422 | Checksum/size/schema/integrity/count mismatch; active generation untouched. |
| Caddy 502 | Service name/port; pod readiness; Caddyfile present in both replicas. |
| Certificate error | DNS for `gochu-ingest` must resolve publicly; Caddy needs the cert. |
| “Replication stale” | No publication within 1800s; check the publisher and workstation. |
| “No replication” | No commit yet; inspect ingest logs and `current.json`. |
