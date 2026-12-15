# DNS-over-HTTPS (DoH) Filtering Resolver — Execution Plan

> **Goal:** Build and operate a real, production-grade RFC 8484 DNS-over-HTTPS filtering resolver (mini-NextDNS / `1.1.1.1`) that showcases **Go, Docker, Kubernetes, Prometheus/Grafana SLOs, Terraform, AWS EKS, and CI/CD** with zero fluff.
>
> **How to use this plan:** Build in **progressive tiers**, not all at once. Stop and update your resume as soon as you complete **Tier 1** or **Tier 2** — **Tier 3** is purely optional bonus differentiation. Tools, directories, and files are introduced **only when you actually need them**, with an explanation of why each exists before you create it.

| Tier | Scope | Estimated Effort | Cloud Cost | Resume Readiness |
|---|---|---|---|---|
| **Tier 1 — Core SRE MVP** | Go DoH server, Redis fail-open, lock-free blocklist, hardened Docker image, Helm on `kind`, Prometheus/Grafana SLOs & alerts, `k6` load test | ~16–20 hrs (Days 1–6) | **\$0** (local `kind`) | **Resume-ready** solid SRE fresher project |
| **Tier 2 — Standout Fresher Project** | Modular Terraform (`VPC`, `EKS`, `IRSA`, `ECR/S3`), live zero-downtime EKS rollout, core Jenkins (or GitHub Actions / ADO) CI/CD pipeline | ~12–15 hrs (Days 7–11) | **\$10–\$15** total (destroy after sessions) | **Top ~10%** standout SRE fresher portfolio |
| **Tier 3 — Optional Extras** | Pick-and-choose upgrades: OTel/Tempo/Loki + Exemplars, Argo Rollouts canary + error-budget CI gate, Terraform drift job, 3 chaos GameDays + postmortems/runbooks | ~6–10 hrs (optional) | Included in Tier 2 budget | **Mid-level polish / "wow" factor** |

---

## System Architecture

Components tagged **`[T3]`** are optional Tier 3 extras added later; everything else is part of **Tier 1–2**.

```text
                                 [ Git Push / PR ]
                                         │
                                         ▼
                     ┌────────────────────────────────────────────┐
                     │    Jenkins on Ephemeral K8s Pod Agents     │  (Tier 2)
                     │ 1. go test + tflint/checkov/tf plan        │
                     │ 2. Docker build + Trivy CVE gate -> ECR    │
                     │ 3. Prometheus 30d Error-Budget Gate [T3]   │◄─────────┐
                     │ 4. Helm Deploy / Argo Canary + Rollback[T3]│          │
                     └──────────────────┬─────────────────────────┘          │
                                        │ deploys                            │
                                        ▼                                    │
[ Clients / k6 ] ──HTTPS──► [ AWS ALB / Ingress ]  (Tier 1: kind / Tier 2: EKS)
                                        │ (Canary split 20%/80% [T3])        │
                                        ▼                                    │
                     ┌────────────────────────────────────────────┐          │
                     │      Go DoH Resolver Pods (HPA / PDB)      │  (Tier 1)│
                     │  RFC 8484 -> Blocklist -> Cache -> Upstream│          │
                     └───────┬──────────┬───────────┬─────────────┘          │
                             │          │           │                        │
                             ▼          ▼           ▼                        │
                        [ Redis ]  [ Upstream   [ /metrics + slog ]          │
                        (L2 Cache)  1.1.1.1 /    (+ OTLP gRPC [T3])          │
                                    8.8.8.8 ]       │                        │
                                                ┌───┴───────────┐            │
[ CronJob: blocklist-sync ] ──► [ S3 / File ]   ▼               ▼            │
                                (Blocklist) [Prometheus]  [Tempo + Loki [T3]]│
                                            (+ Exemplars[T3])   │            │
                                                └───┬───────────┘            │
                                                    ▼                        │
                                      [ Grafana + Alertmanager ]─────────────┘
                                      (SLO Burn Alerts -> Webhook + Runbook)
```

---

## SLIs, SLOs & Alerting Contract

Defined upfront so every metric, dashboard, and alert serves one coherent specification starting in **Tier 1 (Phase 2)**:

| Service Level Indicator (SLI) | 30-Day SLO Target | Error Budget (30d) | PromQL Basis |
|---|---|---|---|
| **Availability:** Non-`SERVFAIL` & non-5xx responses / total queries | **99.95%** | **21.6 min** | `1 - (rate(doh_requests_total{rcode=~"SERVFAIL\|5.."}[5m]) / rate(doh_requests_total[5m]))` |
| **Cache-Hit Latency:** Cached queries completing `< 25ms` | **99.0%** (`p99 < 25ms`) | **7.2 hrs** | `histogram_quantile(0.99, sum by (le) (rate(doh_request_duration_seconds_bucket{cache_status="hit"}[5m])))` |
| **Cache-Miss Latency:** Upstream queries completing `< 150ms` | **99.0%** (`p99 < 150ms`) | **7.2 hrs** | `histogram_quantile(0.99, sum by (le) (rate(doh_request_duration_seconds_bucket{cache_status="miss"}[5m])))` |

### Multi-Window, Multi-Burn-Rate (MWMBR) Alerting Rules
- **Critical (Page):** `14.4x` burn rate over **both** `1h` and `5m` windows (burns 2% of 30d budget in 1 hour). *(Also triggers auto-abort canary in Tier 3 Extra B.)*
- **Warning (Ticket):** `6x` burn rate over **both** `6h` and `30m` windows (burns 5% of 30d budget in 6 hours).
- **CI/CD Error-Budget Gate *(Tier 3 Extra B)*:** Before promoting to `prod`, `ci/scripts/check_budget.sh` queries Prometheus for remaining 30-day budget; if `<= 0%`, non-`fix:` commits are blocked automatically.

---

## Tier 1 — Core SRE MVP (Local \$0 on `kind` — Resume-Ready)

> Complete Phases 1 and 2 locally at **\$0 cost**. When Tier 1 passes its exit gate, you already have a complete, demonstrable, resume-ready SRE project.

### Phase 1: Core Go DoH Service + Hardened Container (Days 1–3 | ~8–10 hrs | 6 Blocks)

#### Tools Needed for Phase 1
Only verify/install these 4 tools now:
- `go` — builds and tests the DoH resolver binary.
- `docker` — builds the multi-stage container image (and runs local Redis during dev).
- `trivy` — scans your built container image for `HIGH`/`CRITICAL` CVEs at the end of Phase 1.
- `curl` — sends real RFC 8484 DoH requests to test `/dns-query`, `/healthz`, `/readyz`, and `/metrics`.

```bash
brew install go trivy # if missing (plus Docker Desktop/OrbStack)
```

#### Block 1–2: RFC 8484 DoH Server + Upstream Resolver

Initialize your Go module right here (create a public GitHub repo like `github.com/Sanjeevliv/doh-resolver` and push when you're ready):
```bash
go mod init github.com/Sanjeevliv/doh-resolver
```

**Files & Directories Introduced Here:**
| Path | Why It Exists |
|---|---|
| `go.mod` / `go.sum` | Declares your Go module import path (`github.com/Sanjeevliv/doh-resolver`) and pins third-party dependencies (`github.com/miekg/dns`, Redis client, Prometheus client) so `internal/...` imports work cleanly. |
| `cmd/` | Standard Go convention for executable entrypoints (`package main`). Keeping binaries here separates startup wiring from reusable logic. |
| `cmd/server/main.go` | Entrypoint for the DoH server binary: loads env config, wires dependencies, starts the HTTP/2 server, exposes `/healthz` and `/readyz`, and handles `SIGTERM` graceful shutdown. |
| `internal/` | Standard Go directory enforced by the compiler for private application packages that external repos cannot import. |
| `internal/doh/` | HTTP handler implementing RFC 8484 `/dns-query` (`POST` binary wireformat and `GET ?dns=<base64url>`) using `miekg/dns`. |
| `internal/resolver/` | Upstream DNS client pool (`1.1.1.1:53`, `8.8.8.8:53`) with per-request timeouts and automatic secondary failover. |

**Tasks:**
- Implement `/dns-query` supporting both `POST` (`Content-Type: application/dns-message`) and `GET` (`?dns=<base64url>`), decoding/encoding DNS wireformat with `github.com/miekg/dns`.
- Add upstream DNS forwarding pool (`1.1.1.1:53`, `8.8.8.8:53`, overridable via env vars for testing/chaos) with per-request `context.WithTimeout` (e.g., `2s`) and automatic fallback to secondary upstream on timeout/`SERVFAIL`.
- Add `/healthz` (always `200` while process is alive) and `/readyz` (flips to `503` immediately on `SIGTERM` so Kubernetes stops sending new traffic while `http.Server.Shutdown()` drains in-flight requests cleanly over `15s`).

#### Block 3–4: Redis L2 Cache + Lock-Free Blocklist

**Files & Directories Introduced Here:**
| Path | Why It Exists |
|---|---|
| `internal/cache/` | Wraps Redis L2 caching of serialized DNS wire bytes (`qname:qtype`) with TTL clamping and fail-open error handling so cache outages never take down DNS resolution. |
| `internal/blocklist/` | Holds the in-memory domain blocklist using `atomic.Pointer[map[string]struct{}]` so hot-reloads never block concurrent DNS reads. |
| `cmd/blocklist-sync/main.go` | Separate lightweight executable (run later as a Kubernetes `CronJob`) that downloads curated ad/malware domain lists, validates formatting & minimum line count, and publishes them safely. |

**Tasks:**
- Store serialized DNS response wire bytes in Redis keyed by `qname:qtype`, clamping TTL (`min 30s`, `max 300s`).
- **Critical SRE behavior — Graceful Degradation (Fail-Open):** If Redis is unreachable or times out (`> 100ms`), **do not fail the DNS query**. Increment `doh_cache_errors_total`, log a structured warning, and fall through directly to upstream DNS.
- Load blocked domains into `atomic.Pointer[map[string]struct{}]` so hot-reloads (`POST /admin/reload` or periodic poll from mounted file/S3) have **zero lock contention** on the read path. Return `0.0.0.0`/`::` (or `NXDOMAIN`) and increment `doh_blocked_total`.
- Build `cmd/blocklist-sync/main.go` to fetch a curated hosts/domain list, sanity-check formatting and minimum entry count (protecting against empty/corrupt upstream feeds), and write to local file/ConfigMap (extended to S3 in Tier 2).

#### Block 5–6: Core Telemetry (Prometheus + JSON Logs) & Hardened Container

**Files & Directories Introduced Here:**
| Path | Why It Exists |
|---|---|
| `internal/telemetry/` | Centralizes observability instrumentation: Prometheus metric registration (`/metrics` handler) and structured JSON logging via `log/slog`. *(Extended with OpenTelemetry tracing & Exemplars in Tier 3 Extra A.)* |
| `Dockerfile` | Multi-stage container recipe that compiles a static Go binary (`CGO_ENABLED=0`) and copies it into a minimal `distroless` non-root image to minimize attack surface and image size. |

**Tasks:**
- **Metrics (Prometheus `/metrics`):** Export `doh_requests_total{rcode,qtype,cache_status}`, `doh_request_duration_seconds` histogram, `doh_cache_errors_total`, `doh_blocked_total`, and `doh_blocklist_entries`.
- **Logs (`log/slog` JSON to stdout):** Log structured JSON fields (`qname`, `qtype`, `rcode`, `cache_status`, `latency_ms`) for every request/error.
- **Hardened `Dockerfile`:** Multi-stage build (`golang:1.23` → `gcr.io/distroless/static-debian12:nonroot`), `CGO_ENABLED=0`, static binary, non-root user, compatible with read-only rootfs.

#### Phase 1 Exit Gate (Must Pass Before Moving On)
- `go test -race ./...` passes (unit tests for `GET`/`POST` wireformat, blocklist match, cache hit/miss, and Redis-down fail-open fallback).
- Real DoH query works: `curl -H 'accept: application/dns-message' 'http://localhost:8080/dns-query?dns=...'` resolves normal domains and blocks test ad domains.
- `docker images` shows final image `< 25 MB`, and `trivy image --severity HIGH,CRITICAL <image>` returns `0` unpatched criticals.

---

### Phase 2: Local Kubernetes (`kind`) + Prometheus/Grafana SLOs + `k6` Load Test (Days 4–6 | ~8–10 hrs | 5 Blocks)

#### Tools Needed for Phase 2
Only verify/install these tools now:
- `kind` — runs a local multi-node Kubernetes cluster inside Docker at \$0 cost.
- `kubectl` — inspects and controls Kubernetes workloads, logs, and probes.
- `helm` — packages your app manifests and installs `kube-prometheus-stack` reproducibly.
- `k6` — generates realistic RFC 8484 DoH load and verifies SLO thresholds + zero-downtime rollouts.
- `jq` — inspects JSON output from Prometheus/Grafana/kubectl queries.

```bash
brew install kind kubectl helm k6 jq # if missing
```

Spin up your local 2-node cluster right before deploying:
```bash
kind create cluster --name doh-dev
kubectl get nodes
```

#### Block 7–8: Production-Grade Helm Chart

**Files & Directories Introduced Here:**
| Path | Why It Exists |
|---|---|
| `deploy/` | Top-level folder keeping Kubernetes deployment manifests and observability configs cleanly separate from Go application code. |
| `deploy/helm/doh-resolver/` | Helm chart (`Chart.yaml`, `values.yaml`, `templates/`) packaging every Kubernetes resource needed to run the resolver safely so the exact same chart deploys to both `kind` (Tier 1) and AWS EKS (Tier 2). |

**Tasks — build the Helm chart with:**
- **`Deployment`** (upgradable to Argo Rollouts `Rollout` in Tier 3 Extra B) + `Service` + `Ingress`.
- **`HorizontalPodAutoscaler` (HPA):** Scale `2 → 8` pods on CPU/QPS.
- **`PodDisruptionBudget` (PDB):** `minAvailable: 1` + `TopologySpreadConstraints` so voluntary drains/node updates never take down all replicas at once.
- **Hardened `SecurityContext`:** `runAsNonRoot: true`, `readOnlyRootFilesystem: true`, `allowPrivilegeEscalation: false`, drop `ALL` Linux capabilities.
- **Zero-downtime shutdown lifecycle:** `preStop: ["sleep", "5"]` + `terminationGracePeriodSeconds: 30` so EndpointSlices/kube-proxy stop routing traffic before the server closes connections.
- **Default-Deny `NetworkPolicy`:** Explicit allow rules only for Ingress controller → DoH `:8080`, DoH → Redis `:6379`, DoH → CoreDNS/Upstream `:53`, and Prometheus → DoH `/metrics`.
- **`CronJob`** running `blocklist-sync` every 6 hours + Redis `Deployment` with `redis_exporter`.

#### Block 9–10: Prometheus, Grafana Dashboards & MWMBR Alerts

**Files & Directories Introduced Here:**
| Path | Why It Exists |
|---|---|
| `deploy/observability/` | Version-controlled Helm values for `kube-prometheus-stack` (Prometheus, Grafana, Alertmanager) so monitoring is reproducible Infrastructure-as-Code—never click-ops. |
| `deploy/observability/dashboards/` | Provisioned Grafana JSON dashboards loaded automatically via sidecar/ConfigMap on cluster startup. |
| `deploy/observability/alerts/slo-rules.yaml` | Kubernetes `PrometheusRule` YAML defining your MWMBR SLO burn alerts and Alertmanager webhook routing (Slack or Discord). |

**Tasks:**
- Deploy `kube-prometheus-stack` on `kind` using `deploy/observability/` Helm values with `ServiceMonitor` scraping DoH `/metrics` and `redis_exporter`.
- Commit two Grafana dashboards as JSON in `deploy/observability/dashboards/`:
  1. **SLO Overview Dashboard:** 30d Availability gauge, Error Budget Remaining %, Fast/Slow Burn Rates, `p50`/`p95`/`p99` cache-hit and cache-miss latency.
  2. **RED & USE Operational Dashboard:** QPS by `qtype`/`rcode`, Cache Hit Ratio %, Blocked Domains/sec, Redis latency, Pod CPU CFS Throttling (`container_cpu_cfs_throttled_periods_total`), Memory RSS vs Limit.
- Commit `deploy/observability/alerts/slo-rules.yaml` with MWMBR rules (`14.4x` critical over `5m/1h`, `6x` warning over `30m/6h`) and Alertmanager webhook notifications to Slack or Discord.

#### Block 11: `k6` Load Test & Local `Makefile`

**Files & Directories Introduced Here:**
| Path | Why It Exists |
|---|---|
| `loadtest/` | Holds synthetic load-testing scripts separate from Go unit tests. |
| `loadtest/doh_load.js` | `k6` script simulating realistic RFC 8484 DNS traffic (70% hot cached domains, 20% uncached unique subdomains, 10% blocked domains) at 100–300 QPS with automated pass/fail SLO thresholds. |
| `Makefile` | Single entry point for repeatable multi-command workflows (`kind-up`, `kind-down`, `loadtest`)—introduced now that you actually have commands worth automating. |

**Tasks:**
- Write `loadtest/doh_load.js` generating the 70/20/10 RFC 8484 DNS query mix with pass/fail thresholds matching your Availability & Latency SLOs.
- Add `kind-up`, `kind-down`, and `loadtest` targets to `Makefile`.

#### Tier 1 Exit Gate (Resume-Ready Checkpoint)
- Running `k6` (`make loadtest`) against `kind` populates both Grafana dashboards live with realistic hit/miss/blocked metrics.
- Triggering a test alert delivers a notification to Slack/Discord.
- Triggering a rolling update (`kubectl rollout restart`) under active `k6` load verifies `0` dropped queries (`0%` 5xx/connection resets).
- *Optional stop point:* You can already polish `README.md` and put Tier 1 on your resume!

---

## Tier 2 — Standout Fresher Project (AWS EKS + Modular Terraform + Core CI/CD)

> Adds production cloud infrastructure, least-privilege IAM, and automated delivery on top of Tier 1. Completing Tier 1 + Tier 2 puts your portfolio ahead of ~90% of SRE fresher applicants.

### Phase 3: AWS Cost Guardrails + Modular Terraform + EKS Deployment (Days 7–9 | ~7–9 hrs | 4 Blocks)

#### Mandatory First AWS Action (Cost Guardrails)
Before provisioning a single cloud resource:
1. **Set an AWS Budgets alert at \$20** (email notifications at 50% and 100%).
2. **Target Total Spend: \$10–\$15** — spin AWS up only while actively working on Tier 2/3, and run **`make aws-down`** (`terraform destroy`) at the end of **every** work session.
3. *(Optional Cloud Swap: Prefer **GCP**? Swap `modules/eks` → GKE Standard/Autopilot, `ECR` → Artifact Registry, `IRSA` → Workload Identity, `S3` → GCS. Everything inside Kubernetes stays identical.)*

#### Tools Needed for Phase 3
Only verify/install these 4 tools now:
- `aws` — AWS CLI for authenticating, updating kubeconfig (`aws eks update-kubeconfig`), and verifying zero orphaned resources.
- `terraform` — provisions and destroys your AWS VPC, EKS, IAM, ECR, and S3 declaratively.
- `tflint` — catches AWS provider misconfigurations and deprecated Terraform syntax before `plan`/`apply`.
- `checkov` — static IaC security scanner flagging insecure defaults (public buckets, overly permissive IAM, unencrypted state) before cloud deployment.

```bash
brew install awscli terraform tflint checkov # if missing
```

#### Block 12–13: Terraform Remote State Bootstrap & Reusable Modules

**Files & Directories Introduced Here:**
| Path | Why It Exists |
|---|---|
| `terraform/` | Isolates all cloud Infrastructure-as-Code from Go source and Kubernetes manifests. |
| `terraform/bootstrap/` | One-time stack creating the versioned, encrypted **S3 remote state bucket** (using Terraform `>= 1.10` native locking `use_lockfile = true`, avoiding DynamoDB cost). Kept separate because state storage must exist before the main `prod` stack initializes. |
| `terraform/modules/` | Reusable, composable infrastructure building blocks so network, cluster, IAM, and storage aren't dumped into one giant `main.tf`. |
| `terraform/modules/vpc/` | 2 AZs, public + private subnets, **1 NAT Gateway** (saves ~\$32/mo vs. multi-NAT while keeping EKS worker nodes realistically private), and required EKS/ALB subnet tags. |
| `terraform/modules/eks/` | Managed EKS cluster, OIDC provider enabled (required for IRSA), and a small managed node group (`2 × t3.medium` or `t3.large` in private subnets). |
| `terraform/modules/iam-irsa/` | Least-privilege IAM Roles for Service Accounts (AWS Load Balancer Controller, `blocklist-sync` S3 writer, DoH pod S3 reader) — **zero static IAM access keys anywhere**. |
| `terraform/modules/storage/` | ECR container repository (with lifecycle policy keeping last 10 images) + private, versioned, server-side-encrypted S3 blocklist bucket. |
| `terraform/environments/prod/` | Environment root (`main.tf`, `variables.tf`, `outputs.tf`, `terraform.tfvars`) that wires all 4 modules together with remote S3 state—mirroring how real teams separate `dev`/`staging`/`prod`. |

**Tasks:**
- Apply `terraform/bootstrap/` once to create the S3 remote state bucket.
- Implement the 4 modules (`vpc`, `eks`, `iam-irsa`, `storage`) and wire them in `terraform/environments/prod/`.
- Run static quality & security checks locally and fix all warnings:
  ```bash
  terraform fmt -check -recursive
  terraform validate
  tflint --recursive
  checkov -d terraform/ --compact
  ```

#### Block 14–15: Provision EKS, Deploy Stack & Verify Zero-Downtime Rollout

**Tasks:**
- Extend `Makefile` with `aws-up` (Terraform apply + kubeconfig + AWS Load Balancer Controller + observability stack + DoH Helm chart) and `aws-down` (delete Ingress first → `terraform destroy`).
- Expose `/dns-query` over HTTPS via AWS ALB Ingress (ACM certificate if using a custom domain like `doh.sanjeevsethi.in`, or TLS ingress).
- Run `k6` at sustained load against the live EKS endpoint while triggering a rolling version update → **verify `0` failed requests (`0%` 5xx/dropped connections)** proving `preStop` + `SIGTERM` graceful drain + PDB work on real AWS infrastructure.
- Run `make aws-down` and confirm **zero orphaned ALBs, NAT Gateways, or EBS volumes** remain.

#### Phase 3 Exit Gate
- `terraform plan` immediately after a clean apply shows `No changes`.
- `k6` confirms zero dropped queries during a live EKS pod rollout.
- `make aws-down` tears down cleanly and AWS Console shows `0` running EC2/EKS/NAT/ELB resources.

---

### Phase 4: Core CI/CD Pipeline (Days 10–11 | ~5–6 hrs | 2 Blocks)

#### Pipeline Platform Choice
- **Primary (Jenkins on Ephemeral K8s Pod Agents):** Deploy Jenkins via the `jenkins/jenkins` Helm chart configured with the **Kubernetes plugin** so every pipeline stage spawns fresh, ephemeral agent pods (`golang`, `terraform`, `trivy`, `kaniko`, `helm`/`kubectl`) rather than stateful snowflake VMs.
- **Optional Swaps:**
  - Prefer **GitHub Actions**? Implement the same 5 stages in `.github/workflows/ci.yml` using GitHub OIDC federation to AWS (zero static keys, zero cluster overhead).
  - Prefer **Azure DevOps (ADO)**? Replace `ci/Jenkinsfile` with `ci/azure-pipelines.yml` using ADO Environments + Approval Gates + OIDC Service Connection.

#### Block 16–17: Declarative CI/CD Pipeline

**Files & Directories Introduced Here:**
| Path | Why It Exists |
|---|---|
| `ci/` | Groups CI/CD pipeline definitions and helper scripts separately from app and infra code. |
| `ci/Jenkinsfile` | Declarative pipeline-as-code automating testing, IaC validation, container CVE scanning, deployment, and post-deploy verification on every commit/PR. |

**Implement these 5 core stages in `ci/Jenkinsfile`:**
1. **Checkout & Unit Tests:** `go test -race ./...` + `golangci-lint` + `helm lint`.
2. **Terraform Validation & Plan:** `terraform fmt -check`, `validate`, `tflint`, `checkov`, `terraform plan -out=tfplan` (manual approval gate before `terraform apply` on infra changes).
3. **Container Build & CVE Gate:** Build image via Kaniko/Docker tagged with immutable `${GIT_COMMIT_SHORT}` (never `:latest`), run `trivy image --exit-code 1 --severity CRITICAL`, push to ECR.
4. **Helm Deploy to EKS:** Upgrade release with the new immutable image tag and verify rollout readiness (`kubectl rollout status`).
5. **Post-Deploy Smoke Test:** Run a 30-second `k6` synthetic check against the live `/dns-query` endpoint.

#### Tier 2 Exit Gate (Standout Fresher Checkpoint)
- End-to-end green pipeline promotes a code change from Git push → tests → Trivy scan → ECR → live EKS → passing `k6` smoke test.
- Manual approval gate guards `terraform apply`.
- `make aws-down` cleanly tears down the session with zero leftover billable resources.

---

## Tier 3 — Optional Extras ("Wow Factor" Differentiation)

> **Only tackle these after Tier 1 + Tier 2 are solid and you can explain every piece confidently.** Each extra is self-contained—pick the ones that excite you most or skip any you don't need.

### Extra A: Full 3-Pillar Observability (OTel Collector + Tempo + Loki + Prometheus Exemplars)

Upgrades Tier 1's metrics + JSON logs into full **Metrics ↔ Traces ↔ Logs** correlation.

**Files Modified Here:**
| Path | Why It's Extended |
|---|---|
| `internal/telemetry/` | Adds OpenTelemetry SDK tracing: root span `doh.resolve` (`dns.qname`, `dns.qtype`, `dns.rcode`, `cache.status`), child spans (`blocklist.check`, `cache.lookup`, `upstream.query`), OTel/Prometheus **Exemplars** attaching `trace_id` to latency histogram buckets, and automatic `trace_id`/`span_id` injection into `log/slog` JSON logs. |
| `deploy/observability/` | Adds Helm values for **OpenTelemetry Collector** (OTLP gRPC `:4317`), **Grafana Tempo**, and **Grafana Loki** (plus Promtail/Alloy); enables `--enable-feature=exemplar-storage` on Prometheus; configures Grafana datasource cross-links (`exemplarTraceIdDestinations` → Tempo, `tracesToLogsV2` → Loki filtered by `trace_id`) as code. |
| `deploy/observability/dashboards/` | Enables **Exemplars toggled ON** on the SLO Overview latency panels so slow-query dots link straight into Tempo. |
| `deploy/helm/doh-resolver/` | Adds a `NetworkPolicy` egress rule permitting DoH → OTel Collector `:4317`. |

**Verification:** Click a high-latency **Exemplar dot** on the Grafana latency panel → confirm it opens the exact **Tempo trace** (`doh.resolve → upstream.query`) → click **Logs for this span** → confirm the matching **Loki JSON log** with the same `trace_id`.

---

### Extra B: Progressive Delivery & Error-Budget CI Gate (Argo Rollouts + Prometheus Gate)

Adds SRE release safety: automated canary analysis with rollback and error-budget deployment freezes.

**Files Added / Modified Here:**
| Path | Why It Exists / Changes |
|---|---|
| `deploy/helm/doh-resolver/` | Upgrades the Kubernetes `Deployment` into an **Argo Rollouts `Rollout`** (`20%` → pause/analyze 2m → `50%` → pause/analyze 1m → `100%`) plus an `AnalysisTemplate` querying Prometheus SLIs (`SERVFAIL < 0.1%`, `p99 < 25ms`). |
| `ci/scripts/check_budget.sh` | Shell script queried by CI that calls the Prometheus HTTP API for remaining 30-day Availability SLO budget; exits non-zero to freeze feature deploys when budget `<= 0%` (unless commit starts with `fix:` or `OVERRIDE_BUDGET=true`). |
| `ci/Jenkinsfile` | Inserts the **Error-Budget Deployment Gate** stage before deploy, replaces the standard Helm deploy with Argo Rollouts canary monitoring (auto-aborting faulty releases in `< 2 min`), and posts a `rollback` annotation to Grafana's `/api/annotations` API on failure. |
| `deploy/observability/dashboards/` | Adds Deployment/Rollback annotation overlays to the SLO Overview dashboard. |

**Verification:**
- Pushing a feature commit while simulated error budget is `0%` gets blocked at the Error-Budget Gate stage.
- A healthy release promotes cleanly `20% → 50% → 100%` and annotates Grafana.

---

### Extra C: Scheduled Terraform Drift Detection

Catches manual AWS Console edits ("ClickOps") that diverge from your Terraform code.

**Files Added Here:**
| Path | Why It Exists |
|---|---|
| `ci/Jenkinsfile.drift` | Scheduled Jenkins job running `terraform plan -detailed-exitcode` (`0` = no drift, `2` = infrastructure drift detected → sends Slack/Discord alert with diff). |
| `runbooks/` | Top-level folder for concise, actionable incident response guides linked directly from Alertmanager and CI alerts via `runbook_url`. |
| `runbooks/terraform-drift.md` | Step-by-step instructions to inspect drift, decide whether to import or revert console changes, and reconcile Terraform state safely. |

**Verification:** Manually change a tag or security-group description in AWS Console and watch `Jenkinsfile.drift` fire a Slack/Discord alert linking to `runbooks/terraform-drift.md`.

---

### Extra D: Gray-Failure Chaos GameDays, Blameless Postmortems & Runbooks

Proves your reliability controls under realistic failure conditions and documents day-2 operations like a production SRE team.

**Files Added / Modified Here:**
| Path | Why It Exists |
|---|---|
| `chaos/` | Reproducible failure-injection scripts run under active `k6` load so resilience claims on your resume are backed by real evidence. |
| `chaos/inc001_bad_canary.sh` | Deploys a broken canary returning `15%` `SERVFAIL` to prove fast-burn alerting and Argo Rollouts auto-rollback (`< 2 min`). *(Requires Extra B.)* |
| `chaos/inc002_upstream_netem.sh` | Injects `tc netem` `300ms` latency + `10%` packet loss on the primary upstream path (a classic gray failure where `/healthz` stays `200 OK` while latency SLO burns) to verify Tempo/Loki triage *(Extra A)* and failover to secondary upstream. |
| `chaos/inc003_redis_cpu_stress.sh` | Deletes the Redis pod and tightens `limits.cpu` to `100m` while ramping `k6` QPS—proving zero 5xx via fail-open cache bypass, spotting `container_cpu_cfs_throttled_periods_total`, and observing HPA scale-out. |
| `incidents/` | Stores blameless postmortems (`INC-001.md` to `INC-003.md`): *Summary, User/SLO Impact, Timeline (UTC), Root Cause, What Went Well, Concrete Action Items*. |
| `runbooks/` (`high-servfail-rate.md`, `latency-slo-burn.md`) | Actionable triage guides with exact `kubectl` and PromQL queries linked directly from Alertmanager `runbook_url` annotations in `deploy/observability/alerts/slo-rules.yaml`. |
| `Makefile` | Adds `chaos-*` convenience targets. |

**Verification:** Execute each GameDay under active `k6` load, capture Grafana (and Tempo/Loki if Extra A is enabled) evidence screenshots, confirm Alertmanager `runbook_url` links resolve, and commit `incidents/INC-001.md` through `INC-003.md`.

---

## Packaging, Demo & Resume Update

Complete this whenever you finish **Tier 1**, **Tier 2**, or any **Tier 3 Extras** (you can publish after Tier 1/2 and update later):

**File Introduced Here:**
| Path | Why It Exists |
|---|---|
| `README.md` | The front door recruiters and interviewers actually read—shows architecture, verified benchmark numbers, and a short visual demo without forcing anyone to deploy your stack. |

**Checklist:**
- Add the architecture diagram and **real measured numbers** (sustained `k6` QPS, cache-hit `p99`, cache-miss `p99`, `0` dropped queries during rolling update, Docker image size, and—if completed—canary rollback time).
- Record a crisp **2–3 minute demo video/GIF** and embed/link it at the top of `README.md`:
  - *Tier 1–2 demo:* Live `k6` load + Grafana SLO dashboard + zero-downtime rolling update (`0` failed requests) + CI pipeline run.
  - *If Tier 3 completed:* Trigger `INC-001` bad canary → burn-rate spike → Exemplar → Tempo trace → Loki log → automatic canary rollback + brief glimpse of `incidents/` postmortems and drift alert.
- Run **`make aws-down`** and verify zero billable AWS resources remain.
- Update [resume6draft.tex](file:///Users/sanjeev/Desktop/Plans/resume/resume6draft.tex#L131-L137) with your verified numbers.

---

## AWS Cost Control Checklist (Run After Every Tier 2 / Tier 3 Cloud Session)

- [ ] Run `kubectl delete ingress --all -A` **before** `terraform destroy` (prevents orphaned AWS ALBs/target groups from blocking VPC deletion).
- [ ] Run `make aws-down` (`terraform destroy -auto-approve`).
- [ ] Check AWS Console Billing / Resource Groups for `0` running: **EKS Clusters, EC2 Nodes, NAT Gateways, Load Balancers (ALB/NLB), Elastic IPs, Unattached EBS Volumes**.
- [ ] Keep S3 Terraform state bucket + ECR repo (pennies/month) or clean up ECR images after demo recording.

---

## Interview Talking Points Cheat Sheet

Tagged by the Tier that unlocks each deep-dive answer:

1. **`[Tier 1]` "Why multi-window multi-burn-rate alerts instead of `error_rate > 1%`?"** — Static thresholds either page on brief transient noise or react too slowly during total outages; MWMBR balances fast detection (`14.4x` over `5m/1h`) with low false positives (`6x` over `30m/6h`) directly tied to error budget consumption.
2. **`[Tier 1]` "What happens when Redis goes down?"** — Fail-open design: `100ms` cache timeout bypasses Redis directly to upstream DNS, preserving Availability SLO at the cost of higher upstream latency (which triggers a separate cache-hit/latency warning).
3. **`[Tier 1 / Tier 2]` "How did you achieve zero dropped requests during Kubernetes deployments?"** — Coordinated `SIGTERM` handling: `/readyz` flips to `503` immediately, `preStop: sleep 5` lets kube-proxy/ALB deregister endpoints before the socket closes, and `http.Server.Shutdown()` drains active HTTP/2 streams alongside `PodDisruptionBudget`.
4. **`[Tier 2]` "How do you keep secrets out of Terraform and Jenkins?"** — Zero static AWS access keys: pods use EKS **IRSA** (OIDC federation), remote state is encrypted in S3 with native locking, and `checkov`/`tflint` + `trivy` run in ephemeral Jenkins Kubernetes pod agents.
5. **`[Tier 3 — Extra A]` "How do you trace a single slow DNS query from a metric spike to a log line?"** — OpenTelemetry SDK attaches `trace_id` to Prometheus histogram **Exemplars** and injects `trace_id` into `log/slog` JSON logs; Grafana links Exemplar → Tempo span waterfall → Loki log stream in 2 clicks.
6. **`[Tier 3 — Extra C]` "How do you prevent someone from clicking around in AWS Console and breaking IaC?"** — Scheduled `Jenkinsfile.drift` runs `terraform plan -detailed-exitcode` and alerts with the exact resource diff on exit code `2`.
