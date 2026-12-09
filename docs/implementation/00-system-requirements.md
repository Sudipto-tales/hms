# 00 — System requirements, VPS capacity, tools

## 1. Production server: Hostinger KVM 2

| Resource | Have | Verdict |
|----------|------|---------|
| CPU | 2 vCPU | **The tightest limit.** Fine for launch; first thing to upgrade. |
| RAM | 8 GB | Comfortable for the full stack (budget below). |
| Disk | 100 GB NVMe | Enough for the database for a long time. **Not** for uploaded files + backups → keep those off the box. |
| Bandwidth | 8 TB/month | Far more than needed (an HMS uses roughly 5–30 GB/month per hospital without file downloads). |

**Answer: yes, enough to launch and run the first customers**, provided:
1. Uploaded files (scans, prescription photos, reports) go to S3-compatible storage
   (Cloudflare R2 / Backblaze B2 / Hostinger object storage), not the local disk.
2. Backups are copied off the VPS every night (same object storage, another bucket).
3. We load-test it (step 13) before promising numbers to customers.

### RAM budget (8 GB)

| Service | RAM |
|---------|-----|
| PostgreSQL (`shared_buffers` 2 GB, cache uses more) | 2.5–3 GB |
| Redis | 0.3–0.5 GB |
| Go API | 0.2–0.5 GB |
| Go worker (Asynq) | ~0.2 GB |
| Caddy/nginx + React static files | ~0.1 GB |
| OS + Docker + monitoring | ~1 GB |
| **Free headroom** | **~3 GB** |

## 2. Capacity estimate (to be confirmed by load test, step 13)

Assumptions: Go API, well-indexed Postgres, most screens = 1–3 small queries,
an active user makes about **1 request every 5–10 s** (clicks, saves, searches, small polling),
reports and PDFs run in the worker, files served from object storage.

On 2 vCPU that works out to roughly **150–300 mixed requests/second** sustained.

| Measure | Estimate |
|---------|----------|
| Users **working at the same moment** (real-time, concurrent) | **~500–1,000** comfortable, peaks to ~1,500 |
| Registered users (logins that exist) | 5,000+ (only concurrent users cost CPU) |
| Live connections for notifications (SSE/WebSocket, mostly idle) | 2,000+ |

How that translates to customers (concurrent staff at the busiest hour):

| Tenant type | Concurrent staff at peak | How many fit |
|-------------|--------------------------|--------------|
| Medical shop / single-doctor clinic | 2–5 | **150–250** |
| Polyclinic / small nursing home (≤ 30 beds) | 10–25 | **30–50** |
| Mid hospital (50–150 beds) | 40–100 | **8–15** |
| Large hospital (300+ beds) | 200+ | 2–3, better on its own server |

### Target decided 2026-12-08: 20 hospitals (hospital category only)

| 20 hospitals of size | Concurrent users at peak | Server |
|----------------------|--------------------------|--------|
| Small (≤ 30 beds) | 200–500 | **KVM 2** is enough |
| Mixed small + mid | 500–1,200 | KVM 2 to start, **KVM 4** by ~10–12 hospitals |
| Mid (50–150 beds) | 800–2,000 | **KVM 4** (4 vCPU / 16 GB), possibly KVM 8 at the top end |

Plan: launch on KVM 2, upgrade when the triggers below fire. No code change needed.

**Earlier mixed estimate (all categories): ~60–100 tenants** (mostly clinics and shops plus a few hospitals)
before an upgrade is needed.

### Disk growth (database only)

| Tenant type | DB growth per year |
|-------------|--------------------|
| Clinic / shop | 0.2–1 GB |
| Mid hospital | 3–10 GB |

With ~60 GB usable for the DB, that is 2–4 years for the target mix. Files would fill
100 GB in months, which is why they go to object storage.

### When to upgrade (watch these, step 11 monitoring)

- CPU above 70% for 15 minutes at the daily peak, or API p95 latency above 300 ms → KVM 4 (4 vCPU / 16 GB).
- Disk above 70% → move files/backups out (if not already) or bigger plan.
- One big hospital joins → give it a dedicated DB (enterprise tier, Doc 01 §2).

Because everything is in Docker Compose with config in env vars, moving to a bigger VPS
is: copy compose file + `.env` + restore the DB backup.

## 3. Docker on the VPS (decided 2026-12-08: yes)

Hostinger KVM plans are full virtual machines, so Docker runs normally (Hostinger even offers an
"Ubuntu 24.04 with Docker" OS template). Why Docker: same setup on laptop and server, one-command
deploy, easy move to a bigger VPS. Overhead on Linux is negligible (~100–200 MB RAM).

Rules to get right:
- **Docker bypasses UFW** for published ports. Publish only Caddy's 80/443. Postgres and Redis
  stay on the internal Docker network (no `ports:`), or bind to `127.0.0.1` only.
- Data lives in **named volumes**; backups dump Postgres (`pg_dump`), never copy the volume while running.
- Set log rotation (`json-file`, `max-size: 10m`, `max-file: 3`) or logs fill the disk.
- Every service has `restart: unless-stopped` and a healthcheck.
- Pin image versions (`postgres:17`, not `latest`).

## 4. Server software (VPS)

| Item | Version | Notes |
|------|---------|-------|
| Ubuntu | 24.04 LTS | |
| Docker Engine + Compose plugin | latest stable | everything else runs in containers |
| Caddy (container) | 2.x | HTTPS for `*.hms.com` (wildcard cert needs DNS challenge) |
| PostgreSQL (container) | 17 | |
| Redis (container) | 7 | |
| UFW firewall | — | only 22, 80, 443 open |
| fail2ban, unattended-upgrades | — | basic hardening |
| Swap file | 2 GB | safety net, not for normal use |

Domain: wildcard DNS `*.hms.com` → VPS IP (needed for tenant subdomains).

## 5. Developer machine

Checked on 2026-12-08 (Ubuntu 24.04, 8 cores, 5.6 GB RAM). Re-checked later the same day: still only Git, Make, Node; **Docker not installed**.

| Tool | Needed | Installed? |
|------|--------|------------|
| Git | any | ✅ 2.43.0 |
| Make | any | ✅ 4.3 |
| Node.js | 22 LTS | ✅ v22.23.5 |
| pnpm | latest | ✅ 12.26.0 via corepack |
| Go | 1.27+ | ✅ go1.27.4 in `~/.local/go` (checksum verified, no sudo) |
| Docker Engine + Compose | latest | ❌ needs sudo, user must run the install |
| golang-migrate (`migrate`) | 4.x | Docker image (not installed) |
| sqlc | 1.x | Docker image (not installed) |
| air | latest | ✅ v1.67.5 (`go install`) |
| golangci-lint | latest | Docker image (not installed) |
| k6 | latest | Docker image (not installed) |

### Decided 2026-12-08: install only the minimum, run the rest from Docker images

| Tool | Where it runs |
|------|---------------|
| Docker Engine + Compose | **install on the machine** (everything else depends on it) |
| Git, Make | already installed |
| Go 1.27 | **install** (editor support via gopls, fast `go test`; could run in `golang:1.25`, but editing is painful) |
| Node 22 + pnpm | Node already installed; pnpm via `corepack enable` (no download) |
| PostgreSQL 17 | Docker image `postgres:17` (Compose service) |
| Redis 7 | Docker image `redis:7-alpine` (Compose service) |
| golang-migrate | Docker image `migrate/migrate` |
| sqlc | Docker image `sqlc/sqlc` |
| golangci-lint | Docker image `golangci/golangci-lint` |
| k6 | Docker image `grafana/k6` |
| air (live reload) | inside the API dev container, or `go install` once Go is there |
| psql client | `docker compose exec db psql` |
| Mail testing, DB admin UI | `axllent/mailpit`, `sosedoff/pgweb` (optional Compose services) |

These are wrapped as `make` targets in step 01 (`make migrate`, `make sqlc`, `make lint`, `make db`).

Install commands (need `sudo`):

```bash
# Go
curl -LO https://go.dev/dl/go1.25.5.linux-amd64.tar.gz   # use latest 1.25.x
sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf go1.25.*.linux-amd64.tar.gz
echo 'export PATH=$PATH:/usr/local/go/bin:$HOME/go/bin' >> ~/.bashrc

# Docker (official script) + run without sudo
curl -fsSL https://get.docker.com | sudo sh
sudo usermod -aG docker $USER   # log out/in after this

# pnpm
corepack enable && corepack prepare pnpm@latest --activate

# Go tools
go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@latest
go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
go install github.com/air-verse/air@latest
curl -sSfL https://raw.githubusercontent.com/golangci/golangci-lint/master/install.sh | sh -s -- -b $(go env GOPATH)/bin

# k6 (later, step 13)
sudo snap install k6
```

Note: the dev machine has 5.6 GB RAM; Postgres + Redis + API in Docker use ~1.5 GB, fine.

## Done when

- [x] Go, pnpm, air, Node, Git, Make report a version (2026-12-08).
- [ ] Docker installed.
- [ ] `docker run --rm hello-world` works without sudo.
- [ ] VPS: Docker, UFW (22/80/443), fail2ban, swap set up; SSH by key only.
- [ ] Wildcard DNS `*.hms.com` (or the real domain) points to the VPS.
- [ ] Object storage bucket chosen for files and backups.

## Notes / decisions

- 2026-12-08: Hospitals only; target 20 hospitals. Docker + Compose confirmed.
- 2026-12-08: KVM 2 accepted for launch. Files and backups go off-box. Upgrade triggers in §2.
- Open: the real domain name; which object storage provider.
