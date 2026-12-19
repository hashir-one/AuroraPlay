# AuroraPlay Architecture & Operations Guide

> **Single-Trunk Repository Layout:** `main` is the single permanent source of truth holding the Go backend/workers, Admin & Public Web UI (`internal/web/`), CLI tools (`cmd/`), deployment configs (`deploy/`), GitHub CI/CD workflows (`.github/workflows/`), Desktop client (`desktop/`), and Android client (`android/`). Feature work uses short-lived `feat/*` or `fix/*` branches; releases use Git tags (`latest`, `app-v*`, `desktop-v*`).

---

## 1. Module Map

### Entrypoints (`cmd/`)
| Package | Purpose |
| :--- | :--- |
| [cmd/bot](cmd/bot) | Main unified binary (`tg-dirl`): runs `BOT_MODE=full` (Bot + Control Plane + Streaming), `BOT_MODE=worker` (HTTP streaming/download worker, optional `STREAM_APP_ONLY=true`), `--healthcheck`, and `--admin-sso`. |
| [cmd/addbots](cmd/addbots) | Interactive CLI utility sharing [internal/tg/promoter.go](internal/tg/promoter.go) helpers to resolve BotFather tokens and bulk-promote bots as admins across channels/groups. |

### Backend & Core Packages (`internal/`)
| Package | Responsibilities |
| :--- | :--- |
| [internal/bot](internal/bot) | Telegram bot command & media reply handlers (`/start`, `/help`, `/link`, `/admin`, `/ping`, `/stats`, `/filestats`, `/ban`, `/unban`, `/maintenance`, `/broadcast`), catalog search UI, and client release publishing via Telegram `/setapp`. |
| [internal/catalog](internal/catalog) | Archive channel indexing (`LOG_CHANNEL` + `tg_catalog_sources`), filename parser, quality scoring/deduplication, and TMDB metadata sync. |
| [internal/config](internal/config) | Thread-safe config loader and runtime hot-patch engine (`RuntimeSettings`, `ApplyRuntimePatch`), persisting settings to PostgreSQL (`tg_node_settings`) or local JSON. |
| [internal/crypto](internal/crypto) | HMAC-SHA256 stateless URL/SSO/Cluster RPC signatures (`Signer`) and AES-256-GCM credential encryption (`EncryptSecretAESGCM` / `DecryptSecretAESGCM`). |
| [internal/db](internal/db) | PostgreSQL (`pgxpool` SSL) schema migrations, catalog/user/app profile storage, Central Bot Pool lease store (`cluster_bot_tokens`), and Onboarding/Fleet tables (`cluster_vps_nodes`, `tg_promoter_state`, `tg_onboarding_jobs`). |
| [internal/provisioner](internal/provisioner) | Pure-Go SSH VPS provisioner (`golang.org/x/crypto/ssh`), DNS & Cloudflare Grey-Cloud preflight, Caddy (`flush_interval -1`) / systemd (`GOMEMLIMIT`) renderers, GitHub Releases `latest` binary updater & SHA-256 verifier, two-stage local/HTTPS health gate. |
| [internal/server](internal/server) | HTTP RFC 9110 `Range`/`HEAD` server, `/watch` web player, `/ops` Admin UI & SSO, Central Bot Pool RPC (`/internal/worker/bots/*`, `/internal/cluster/*`), Mobile/Desktop REST & OTA APIs, and Onboarding/Fleet API (`/ops/api/onboarding*`, `/ops/api/vps-fleet*`). |
| [internal/state](internal/state) | Metrics, bandwidth tracking, 3-tier Elastic Cluster `NodePool` & `HeartbeatPusher`, `KeepAlivePinger`, and `BotPoolController` dynamic lease reconciler. |
| [internal/stream](internal/stream) | `1 MiB` aligned Telegram MTProto chunk fetcher (`TelegramFetcher`), range-bounded prefetcher (`STREAM_PREFETCH_CHUNKS`), multi-bot striping (`StreamStripeBots`), and LRU chunk cache (`CHUNK_CACHE_MB`). |
| [internal/tg](internal/tg) | MTProto `gotd/td` worker pool (`Pool`), runtime dynamic bot login/release (`AssignBotToken`/`ReleaseBot`), media resolver, and `PromoterService` (interactive web Phone -> OTP -> 2FA + aged `addbots.session.json` import + multi-chat promotion). |
| [internal/version](internal/version) | Build semantic version (`Version`), Git commit (`Commit`), build timestamp (`BuildTime`), and cluster commit matching helpers. |
| [internal/web](internal/web) | Embedded web templates: `home.html` (public site/download page), `watch.html` (HTML5 player), and `admin.html` (`/ops` cluster dashboard, Onboarding Wizard & VPS Fleet UI). |

### Android Client (`android/`) & Deployment (`deploy/`)
| Path | Contents |
| :--- | :--- |
| [android/](android) | **AuroraPlay** Kotlin / Jetpack Compose Android app (`in.hxdev.auroraflix`), ExoPlayer `ClusterRangeDataSource`, user/profile/watchlist sync, background Music Studio, and OTA self-updater. |
| [deploy/node3/](deploy/node3) | Dedicated Tier-1 app-stream Docker & systemd references (`Dockerfile.node3`, `compose.node3.yml`, `tg-dirl-node3.service`, `Caddyfile.node3`, `.env.node3.example`). |
| [deploy/scripts/](deploy/scripts) | Operational host scripts including `update-main.sh` (`aurora-update-main`) with SHA-256 verification and automatic health-check rollback. |
| [deploy/systemd/](deploy/systemd) | Standard VPS systemd unit (`tg-dirl.service`). |

---

## 2. Live Cluster Topology Template

| Node / Role | Tier & Mode | Role & Service | Deployment Target |
| :--- | :--- | :--- | :--- |
| Public storefront (`play.hxdev.in`) + `<coordinator-host>` | **Main Coordinator** (`BOT_MODE=full`) | Bot polling, catalog, PostgreSQL SSL (`5432`), `/ops` Admin + Onboarding Wizard + Central Bot Pool Controller, public `play.hxdev.in` site, `1` coordinator bot (`anchor_bots: 1`). Service: `tg-dirl.service`. | Binary updated via [deploy/scripts/update-main.sh](deploy/scripts/update-main.sh) from GitHub Release `latest`. |
| `<tier1-node.example>` | **Tier-1 App Dedicated** (`BOT_MODE=worker`, `STREAM_APP_ONLY=true`) | Dedicated Android & Desktop `AuroraPlay` stream node (`5` Anchor bots). Service: `tg-dirl-node3.service` (or `deploy/node3/Dockerfile.node3`). | 1-click GitHub `latest` rolling upgrade via `/ops -> Workers -> VPS Fleet`. |
| `<hybrid-node.example>` (1..N) | **Tier-2 Hybrid** (`BOT_MODE=worker`) | Web/App overflow + direct IDM/FDM downloads (`3` Anchor bots each + auto-scaling `Free Warm` leases). Service: `tg-dirl.service`. | 1-click GitHub `latest` rolling upgrade via `/ops -> Workers -> VPS Fleet`. |
| `<standby-worker.example>` | **Tier-3 Cold Standby** (`BOT_MODE=worker`, `MIN_ANCHOR_BOTS=0`) | Koyeb `512 MB` elastic overflow containers (`0` bots until Main pre-arms/spills over). | Auto-deployed by Koyeb directly from root [Dockerfile](Dockerfile) on `main`. |

---

## 3. GitHub Actions CI/CD Workflows

| Workflow | Trigger | What It Verifies / Publishes |
| :--- | :--- | :--- |
| [.github/workflows/ci.yml](.github/workflows/ci.yml) | Push (`main`, `feat/**`, `fix/**`), PR -> `main`, `workflow_dispatch` | Path-filtered fast CI: runs **`go-verify`** (`go mod verify`, `go vet ./...`, `go test -race -v ./...`, Linux `amd64`/`arm64` builds) only when Go/Docker files change, and **`android-verify`** (`./gradlew testDebugUnitTest assembleDebug`) only when `android/**` changes. |
| [.github/workflows/release-worker.yml](.github/workflows/release-worker.yml) | Push to `main` (`cmd/**`, `internal/**`, `deploy/scripts/**`, `go.mod`, `go.sum`), `workflow_dispatch` | **Staged CI/CD:** `go vet` + `go test -race` -> builds static `tg-dirl-linux-amd64`/`arm64` + `SHA256SUMS.txt` (`latest`) & GHCR container image -> runs **Stage 1 Canary (`1–2` workers)** -> **Stage 2 Main + `play.hxdev.in` gate** -> **Stage 3 Fleet & Standby hooks** on the locked `aurora-prod` VPS runner. |
| [.github/workflows/release-android.yml](.github/workflows/release-android.yml) | Tag `app-v*`, `workflow_dispatch` | Runs `./gradlew testDebugUnitTest`, signs APK cleanly when `ANDROID_KEYSTORE_B64` & `ANDROID_KEYSTORE_PROPERTIES` GitHub Secrets are configured (or packages unsigned APK artifact safely otherwise), computes `.sha256.txt`, and publishes to GitHub Release `app-v*`. |

---

## 4. Day-2 Operations Cheat Sheet

### Ship a Go Backend or Worker Update
1. Push commit / merge PR into `main` -> wait for `Release Worker Binaries` (`latest`) to turn green:
   ```powershell
   gh run list --limit 4
   ```
2. Update all VPS workers in one click from `/ops` → **Workers** → **VPS Fleet & GitHub Updates** → **Update All Nodes from GitHub**.
3. Update Main (`<coordinator-host>`) safely with automatic rollback protection:
   ```bash
   ssh <coordinator-host> "aurora-update-main"
   ```
   *(Initial setup on Main: `sudo install -m 0755 deploy/scripts/update-main.sh /usr/local/bin/aurora-update-main`.)*
4. Koyeb standby containers (`<standby-worker.example>`) auto-build directly from `main`.

### Ship an Android App Update (`v1.x.x`)
1. Bump `versionCode` and `versionName` in [android/app/build.gradle.kts](android/app/build.gradle.kts).
2. Commit & push to `main` (`ci.yml` validates unit tests + debug build), and push release tag:
   ```bash
   git tag app-v1.1.3 && git push origin app-v1.1.3
   ```
   Or build locally cleanly on Windows: `cd android ; .\gradlew.bat assembleRelease`.
3. Publish the signed APK via `cmd/deploy` or `/ops` (updates `play.hxdev.in/downloads`, OTA metadata, and Telegram `/app`).

### Add New Bots + New VPS (Zero-Touch)
1. Switch Cloudflare DNS for the new subdomain (e.g. `https://worker-n.example.com`) to **DNS Only (Grey Cloud)**.
2. Open `/ops` → **Workers** → **Zero-Touch Onboarding Wizard**:
   - Paste BotFather tokens + pick target channels/groups -> click **Launch Zero-Touch Onboarding**.
   - If using **Bots + Provision New VPS**, fill domain, role (`hybrid` / `stream_app` / `standby`), SSH IP & password -> Main provisions swap, Caddy, GitHub `latest` binary, systemd, opens UFW, verifies `/healthz`, and hot-reloads cluster routing with zero Main downtime.
   - If the VPS firewall blocks ports `80/443`, open them in your cloud security list and click **Retry TLS Verify**.

### Quick Diagnostics
```powershell
# Inspect recent GitHub Actions CI & release runs
gh run list --limit 8

# Check live Linux logs on Main
ssh <coordinator-host> "journalctl -u tg-dirl.service -n 80 --no-pager"

# Quick local Windows test on touched package (let GitHub ci.yml run full -race on Linux)
go vet ./... ; go test -p 2 -count=1 ./internal/server/...
```
