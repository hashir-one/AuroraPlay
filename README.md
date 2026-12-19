# AuroraPlay — All-In-One Streaming Studio & Cluster Ecosystem

[![CI](https://github.com/hashir-one/AuroraPlay/actions/workflows/ci.yml/badge.svg)](https://github.com/hashir-one/AuroraPlay/actions/workflows/ci.yml)
[![Main Site](https://img.shields.io/badge/Main%20Site-play.hxdev.in-dfc053?style=flat)](https://play.hxdev.in)
[![Aurora Music](https://img.shields.io/badge/Aurora%20Music-play.hxdev.in%2Fmusic-38bdf8?style=flat)](https://play.hxdev.in/music/)
[![Downloads](https://img.shields.io/badge/Downloads-Android%20%26%20Windows-22c55e?style=flat)](https://play.hxdev.in/downloads)
[![Main Server](https://img.shields.io/endpoint?url=https%3A%2F%2Fplay.hxdev.in%2Fapi%2Fpublic%2Fstatus-badge%3Fmetric%3Dserver)](https://play.hxdev.in/#system)
[![Running Nodes](https://img.shields.io/endpoint?url=https%3A%2F%2Fplay.hxdev.in%2Fapi%2Fpublic%2Fstatus-badge%3Fmetric%3Dnodes)](https://play.hxdev.in/#system)
[![Cluster Workers](https://img.shields.io/endpoint?url=https%3A%2F%2Fplay.hxdev.in%2Fapi%2Fpublic%2Fstatus-badge%3Fmetric%3Dworkers)](https://play.hxdev.in/#system)

**Quick Links:** [Live Sites](#live-sites) • [Cluster Status](#live-server--cluster-status) • [1-Line VPS Install](#1-1-line-fresh-ubuntu-vps-installer-web-gui-setup-wizard) • [How It Works](#how-it-works) • [System Architecture](#system-architecture) • [Multi-Node Cluster](#multiple-node-delivery-cluster) • [Auto-Deploy & Provisioning](#automated-provisioning-cicd--rolling-auto-deploy) • [Clients (`v1.2.0`)](#client--platform-matrix) • [Setup & CLI](#quick-setup--development) • [Bot Commands](#bot-commands) • [ARCHITECTURE.md](ARCHITECTURE.md)

**AuroraPlay** (formerly **`tg-dirl`**) is a unified **All-In-One Streaming Studio** uniting **Movies, Series, Live TV, and Hi-Res Aurora Music** behind a single Go control plane, a shared account & multi-profile identity (`X-Profile-Id`), an elastic multi-node Telegram MTProto streaming cluster, and native clients for **Web, Windows Desktop (`v1.2.0`), Android (`v1.2.0`), and Telegram**.

> [!NOTE]
> **Repository Rename & Legacy Runtime Identifiers:** The GitHub repository was renamed from `hashir-one/tg-dirl` to **`hashir-one/AuroraPlay`**. To preserve zero-downtime compatibility with existing Linux servers and rolling updates, the internal Go module (`go.mod`), Linux release binary (`tg-dirl-linux-{amd64,arm64}`), and systemd unit (`tg-dirl.service`, `/etc/tg-dirl/tg-dirl.env`) still keep `tg-dirl` filenames on VPS hosts.

---

## Live Sites

| Experience | Live URL | Purpose |
| :--- | :--- | :--- |
| **Main Web Showcase** | [play.hxdev.in](https://play.hxdev.in) | Public streaming portal, library search, title detail pages & HTML5 Plyr player |
| **Aurora Music Studio** | [play.hxdev.in/music/](https://play.hxdev.in/music/) | Standalone Spotify-grade Web PWA with Taste Onboarding, Taste Radio, Synced Lyrics, 10-Band EQ & 36-Bar Visualizer |
| **App & Desktop Downloads** | [play.hxdev.in/downloads](https://play.hxdev.in/downloads) | Dedicated release page for **Android APK (`v1.2.0`)** and **Windows Desktop (`v1.2.0`)** installers with SHA-256 checksums |

---

## Live Server & Cluster Status

Real-time infrastructure status is published from **[play.hxdev.in/#system](https://play.hxdev.in/#system)** via sanitized public endpoints (`/api/public/status` and `/api/public/status-badge`) with all internal node hostnames, IPs, and coordinator admin paths anonymized:

[![Main Server](https://img.shields.io/endpoint?url=https%3A%2F%2Fplay.hxdev.in%2Fapi%2Fpublic%2Fstatus-badge%3Fmetric%3Dserver)](https://play.hxdev.in/#system)
[![Running Nodes](https://img.shields.io/endpoint?url=https%3A%2F%2Fplay.hxdev.in%2Fapi%2Fpublic%2Fstatus-badge%3Fmetric%3Dnodes)](https://play.hxdev.in/#system)
[![Cluster Workers](https://img.shields.io/endpoint?url=https%3A%2F%2Fplay.hxdev.in%2Fapi%2Fpublic%2Fstatus-badge%3Fmetric%3Dworkers)](https://play.hxdev.in/#system)
<br/>
[![Tier-1 App Nodes](https://img.shields.io/endpoint?url=https%3A%2F%2Fplay.hxdev.in%2Fapi%2Fpublic%2Fstatus-badge%3Fmetric%3Dtier1)](https://play.hxdev.in/#system)
[![Tier-2 Hybrid Nodes](https://img.shields.io/endpoint?url=https%3A%2F%2Fplay.hxdev.in%2Fapi%2Fpublic%2Fstatus-badge%3Fmetric%3Dtier2)](https://play.hxdev.in/#system)
[![Tier-3 Cold Standby](https://img.shields.io/endpoint?url=https%3A%2F%2Fplay.hxdev.in%2Fapi%2Fpublic%2Fstatus-badge%3Fmetric%3Dtier3)](https://play.hxdev.in/#system)

| Component | What It Tracks |
| :--- | :--- |
| **Main Coordinator Server** | Control plane health (`Online` / `Maintenance` / `Starting`), uptime & cluster router ([play.hxdev.in](https://play.hxdev.in)) |
| **Total Running Nodes** | Live running vs standby & offline nodes across Coordinator + Tier 1–3 |
| **Active Worker Bots** | Combined healthy MTProto bots pooled across active nodes |
| **Tier-1 Dedicated App Nodes** | `STREAM_APP_ONLY=true` primary Android & Desktop playback nodes |
| **Tier-2 Hybrid Workers** | Web `/watch`, `/dl/` download & idle app-overflow worker nodes |
| **Tier-3 Cold Standby** | Auto-warmed spillover burst containers (`MIN_ANCHOR_BOTS=0`) |

> [!TIP]
> View per-node anonymized status cards (`Main Coordinator`, `Tier-1 Stream #N`, `Tier-2 Hybrid #N`, `Tier-3 Standby #N`), running counts, and Main Server uptime live on **[play.hxdev.in/#system](https://play.hxdev.in/#system)** or inspect the JSON feed at **[`GET /api/public/status`](https://play.hxdev.in/api/public/status)**.

---

## How It Works

Traditional bots dump media behind single-process relays or force users across separate apps and logins. **AuroraPlay** separates the **Control Plane** from the **Data Plane**:

1. **Zero-Disk Telegram Chunk Pipeline:** Media stays inside private Telegram channels (`0–4 GB`). Go MTProto (`gotd/td`) workers fetch strictly `1 MiB` (`1,048,576`-byte) aligned slices via `upload.getFile`, enforce full **RFC 9110 `Range` (`206 Partial Content`) / `HEAD` / `ETag`**, prefetch a bounded sliding window (`STREAM_PREFETCH_CHUNKS`), stripe segments across healthy bots, and make **zero database queries while streaming bytes**.
2. **One Account, Every Media Type:** Logging in once unlocks Movies & Series (`internal/catalog/` + TMDB), Live TV (`internal/iptv/` `iptv-org` channels), and Hi-Res Aurora Music (`internal/music/` + BaRT Taste Radio + 10-band DSP + 36-bar FFT spectrum visualizer), with per-profile watch progress, likes, playlists, PINs, and Kids mode (`X-Profile-Id`).
3. **Intelligent Multi-Node Routing:** A Main Coordinator watches live push/pull load across **3 tiers of streaming workers**, routing Android/Desktop streams, Web `/watch` playback, and IDM/FDM `/dl/` downloads without saturating any single VPS or leaking Telegram internals.
4. **Automated Everything:** A **1-line Ubuntu bootstrapper + Web GUI Setup Wizard** brings up Main from scratch cleanly, while zero-touch SSH provisioning, encrypted central bot leasing, GitHub CI releases, rolling staged fleet deployments, and client `/downloads` OTA updates are built straight into the repo.

---

## System Architecture

```mermaid
flowchart TB
    subgraph Clients["Client Surfaces (Single Unified Auth + Profiles)"]
        WEB["Web Studio (/ • /downloads • /title • /watch • /music)"]
        WIN["Windows Desktop v1.2.0 (Qt 6 + libmpv + WASAPI FFT + MSI OTA)"]
        AND["Android Mobile & TV v1.2.0 (Compose + ExoPlayer + Media3 Music DSP)"]
        TGB["Telegram Bot (/search • /link • /app • /admin)"]
    end

    subgraph Control["Main Coordinator (BOT_MODE=full)"]
        API["Control Plane & HTTP Server (/api/* • /ops • /downloads • /watch)"]
        CAT["Catalog (TMDB), Live TV (IPTV) & Aurora Music Engine (BaRT Radio)"]
        POOL["Central Bot Pool Controller (AES-256-GCM Leases / 10s Reconcile)"]
        RTR["3-Tier Elastic Router (Heartbeat 4s + Rendezvous Affinity)"]
        PROV["Zero-Touch SSH Provisioner & Rolling Fleet Upgrader"]
        PG[("PostgreSQL SSL + JSON Fallback")]
    end

    subgraph Fleet["3-Tier Multi-Node Delivery Fleet (GOTD MTProto -> 1 MiB Chunks)"]
        T1["Tier-1: Dedicated App Nodes (BOT_MODE=worker, STREAM_APP_ONLY=true, 5 Anchor Bots)"]
        T2["Tier-2: Hybrid Workers (BOT_MODE=worker, Web/DL + Idle App Borrow, 3 Anchor Bots)"]
        T3["Tier-3: Cold Standby (Koyeb 512MB, MIN_ANCHOR_BOTS=0, Keep-Alive 240s, Spill >=85%)"]
        TG[("Telegram Broadcast Channels & Storage (0–4 GB)")]
    end

    subgraph Auto["Automated CI/CD & Client Release Pipeline"]
        GH["GitHub Actions (ci.yml • release-worker latest • app-v* • desktop-v*)"]
        DEP["cmd/deploy CLI (-build APK / -desktop MSI+EXE+ZIP -> /ops & Telegram)"]
    end

    Clients -->|"REST API, Auth & Metadata"| API
    API --> CAT
    API --> PG
    POOL --> PG
    TGB --> API

    Clients -->|"RFC 9110 Range Media Streams"| RTR
    RTR -->|"Android & Desktop Primary + Mirrors"| T1
    RTR -->|"Web /watch & /dl/ + Idle Overflow"| T2
    RTR -->|"Spillover Burst (Above 85% VPS Load)"| T3

    T1 -->|"HMAC Heartbeat (4s) + Bot Leases"| POOL
    T2 -->|"HMAC Heartbeat (4s) + Bot Leases"| POOL
    T3 -->|"HMAC Heartbeat (4s) + Bot Leases"| POOL

    T1 <-->|"Aligned 1 MiB MTProto Reads"| TG
    T2 <-->|"Aligned 1 MiB MTProto Reads"| TG
    T3 <-->|"Aligned 1 MiB MTProto Reads"| TG

    GH -->|"Static Linux amd64/arm64 + SHA256SUMS.txt"| PROV
    PROV -->|"Zero-Touch Provision & Rolling Upgrade"| T1
    PROV -->|"Zero-Touch Provision & Rolling Upgrade"| T2
    GH -->|"Container Deploy (Dockerfile)"| T3
    DEP -->|"Upload + SHA-256 Verify"| API
```

---

## Multiple-Node Delivery Cluster

The cluster engine ([internal/state/nodes.go](internal/state/nodes.go), [internal/state/heartbeat.go](internal/state/heartbeat.go), [internal/state/bot_controller.go](internal/state/bot_controller.go), [internal/state/keepalive.go](internal/state/keepalive.go)) coordinates unlimited remote nodes without duplicate bot sessions or wasted RAM.

### 1. Coordinator vs. Worker Nodes
- **Main Coordinator (`BOT_MODE=full`):** Runs Telegram bot polling, archive/TMDB/IPTV indexing, `/ops` Admin Dashboard, Central Bot Pool leases, Elastic Router, PostgreSQL migrations, Aurora Music Studio (`/music/`), and public web hub (`/`, `/downloads`). Can also serve fallback streams (`WORKER_INCLUDE_SELF=true`).
- **Stream Workers (`BOT_MODE=worker`):** Stateless HTTP range-streaming nodes with bot command polling disabled. Each worker must share Main's **`SECRET_KEY`** and **`LOG_CHANNEL`**, use a distinct `NODE_ID`, and receive healthy admin bots (via `MULTI_TOKENS` or leased dynamically from Main's Central Bot Pool).
  - Setting **`STREAM_APP_ONLY=true`** turns a VPS into a **Tier-1 dedicated app node**: native Android & Desktop app requests succeed cleanly while browser hits to direct `/dl/`, `/stream/`, or `/meta/` routes receive an instant stylized **humor/decoy block page** ([humor.html](internal/web/humor.html)) so heavy browser downloads cannot starve app playback.

### 2. Three-Tier Elastic Topology & Anti-Disturb Policy
| Tier | Role & Config | Bot Strategy | Traffic Served & Elasticity |
| :--- | :--- | :--- | :--- |
| **Coordinator** | Main (`BOT_MODE=full` behind [play.hxdev.in](https://play.hxdev.in)) | **`1` Anchor Bot** (coordinator) + Central Bot Pool | Bot polling, catalog/IPTV indexing, `/ops` Admin UI, Music Studio, Postgres SSL & worker routing. |
| **Tier-1 (`stream_app`)** | Dedicated app VPS nodes (`STREAM_APP_ONLY=true`) | **`5` Anchor Bots** + dynamic burst scaling (up to `12` per node) | Primary origin + prioritized mirror list for Android & Desktop `AuroraPlay` playback. Never handles browser `/dl/` bulk traffic. |
| **Tier-2 (`hybrid`)** | Mixed VPS worker nodes (`BOT_MODE=worker`) | **`3` Anchor Bots** + dynamic scaling | Serves `/watch` HTML5 streaming, IDM/FDM `/dl/` downloads, and allows **idle borrowing** for app overflow once downloads stay quiet (`15s` hold) with anti-disturb headroom protection. |
| **Tier-3 (`standby`)** | Cold-standby PaaS containers (`MIN_ANCHOR_BOTS=0`, e.g. Koyeb `512 MB`) | **`0` Bots at rest** ("assign only as needed") | Kept warm by Main's `KeepAlivePinger` (`240s` GET). Pre-arms standby leases at **75%** aggregate VPS load and absorbs spillover traffic above **85%** load (with `20s` recovery hysteresis before scaling back down). |

### 3. Traffic Routing, Sticky Affinity & Real-Time Telemetry
- **Routing Modes (`WORKER_ROUTING_MODE`):** Supports **`mirror`** (default: returns ordered Tier-1 + Tier-2 + `?local=1` mirror list to native clients & `/watch` / `.m3u`), **`redirect`** (HTTP `302` to least-loaded healthy node), **`split`** (distributes byte ranges across healthy workers), or **`off`** (Main-only).
- **Weighted Rendezvous Affinity (`PickAffinityTarget`):** Long open-ended streams (Android, VLC, browser video) stick consistently to the same warm node across startup probes and seeks while that node stays healthy and below **80%** capacity and **85%** RAM (`4s` optimistic dispatch tracking bridges bursts between telemetry updates).
- **Push + Pull Telemetry:** Workers push HMAC-signed JSON telemetry (`POST /internal/cluster/heartbeat`) every **`4s`**—plus immediate `500ms`-throttled event pushes on saturation, memory spikes, or `FLOOD_WAIT`—backed by **`5s` `/healthz` probes** if heartbeats go silent.

### 4. Central Bot Pool (`cluster_bot_tokens`)
Instead of manually juggling tokens in every VPS `.env`, admins add encrypted BotFather tokens (AES-256-GCM via `internal/crypto`) into Main's **Central Bot Pool**:
- Main's `BotPoolController` runs every **`10s`**, issues HMAC-signed bot leases (`/internal/worker/bots/assign`, `/internal/worker/bots/release`) with a **`120s` TTL**, prevents two workers from ever logging into the same bot token simultaneously (eliminating MTProto split-brain disconnects), and dynamically shifts spare bots onto whichever Tier-1/Tier-2/Tier-3 node is under load or experiencing Telegram `FLOOD_WAIT`.

### 5. Stealth Operations & Dynamic Humor Defense
- In stealth mode, probing `/admin` or unknown paths returns **dynamic contextual humor/decoy pages** (`404` HTML for browsers via [internal/web/humor.html](internal/web/humor.html)), while owners authenticate cleanly via Telegram `/admin` -> signed one-time **`/sso/{token}`** landing on `/ops`.
- Unauthorized or browser-blocked worker paths (`/__decoy`, worker root `/`, blocked `STREAM_APP_ONLY` URLs) similarly render clean humor responses without leaking internal topology.

---

## Automated Provisioning, CI/CD & Rolling Auto-Deploy

### 1. Zero-Touch Bot + SSH VPS Onboarding (`/ops` -> Onboarding)
Powered cleanly by Pure Go (`internal/provisioner/vps.go` + [internal/server/onboarding.go](internal/server/onboarding.go)) with live streaming logs in `/ops`:

| Step | What Happens Automatically |
| :--- | :--- |
| **1. DNS & Cloudflare Preflight** | Resolves the worker subdomain and rejects Cloudflare Orange-Cloud proxy IPs (`ErrCloudflareProxiedDNS`), ensuring **DNS Only (Grey Cloud)** for direct streaming & Let's Encrypt TLS. |
| **2. Pure-Go SSH Connect & Probe** | Connects via password or private key (`ssh.Client` with root fallback), detects `amd64`/`arm64` architecture, OS distro, RAM MiB, free disk, and port `80/443` blockers. |
| **3. System Prep** | Initializes `/opt/tg-dirl` & `/etc/tg-dirl`, allocates `/swapfile` (`<= 3072 MiB` when disk permits), stops conflicting `nginx`/`apache2`/`httpd`, configures UFW rules (`80`/`443`), and installs **Caddy** reverse proxy (`flush_interval -1`). |
| **4. Binary Install + SHA-256** | Downloads static `tg-dirl-linux-{amd64,arm64}` + `SHA256SUMS.txt` from GitHub Releases **`latest`** (with direct self-binary SSH stream fallback on Linux). |
| **5. Env, Systemd & Two-Stage Health Gate** | Writes hardened worker env, systemd unit (`GOMEMLIMIT`), starts services, verifies local `http://127.0.0.1:8080/healthz`, and validates public HTTPS TLS (`VerifyPublicHealthz`). |
| **6. Bot Promotion & Cluster Attach** | Optionally resolves/promotes new BotFather tokens in `LOG_CHANNEL` & catalog chats (`internal/tg/promoter.go`), links encrypted SSH creds, and registers the node live in Main's `NodePool` with zero coordinator downtime. |

### 2. GitHub Actions CI/CD Workflows (`.github/workflows/`)
| Workflow | Trigger | Verified Pipeline & Auto-Published Assets |
| :--- | :--- | :--- |
| **[ci.yml](.github/workflows/ci.yml)** | Push (`main`, `feat/**`, `fix/**`), PR -> `main` | Path-filtered fast CI: **`go-verify`** (`go mod verify`, `go vet ./...`, `go test -race -v ./...`, Linux `amd64`/`arm64` builds + CLI binaries), **`android-verify`** (`./gradlew testDebugUnitTest assembleDebug`), and **`desktop-verify`** (`windows-latest` Qt 6.8 + MSVC + `libmpv` + `build-desktop.ps1`). |
| **[release-worker.yml](.github/workflows/release-worker.yml)** | Push to `main` touching `cmd/**`, `internal/**`, `deploy/scripts/**`, `go.mod`, `go.sum`, workflow | **Staged CI/CD:** runs `go vet` & `go test -race`, builds `amd64`/`arm64` + `SHA256SUMS.txt` (`latest`) & GHCR container image, then runs **Stage 1 Canary (`1–2` workers + `10s` soak)** -> **Stage 2 Main Coordinator (`8s` soak + `play.hxdev.in` gate)** -> **Stage 3 Fleet & Standby hooks**. |
| **[release-android.yml](.github/workflows/release-android.yml)** | Tag `app-v*` (or manual dispatch) | Runs Android JUnit tests, decodes optional release signing keystore secrets, builds `assembleRelease` APK + `.sha256.txt`, and publishes GitHub Release `app-v*`. |
| **[release-desktop.yml](.github/workflows/release-desktop.yml)** | Tag `desktop-v*` (or manual dispatch) | Installs Qt 6.8 MSVC + `libmpv`, runs CMake/CTest + QML verification + WiX MSI / NSIS / ZIP packaging, and publishes desktop release assets. |

### 3. Staged Canary Continuous Deployment (CD) & Auto-Rollback
- **VPS-Side Agent & Key Isolation:** Deployment runs via a command-restricted self-hosted runner on Main (`aurora-runner.service` / `aurora-cd` user limited solely to [deploy/scripts/cd-dispatch.sh](deploy/scripts/cd-dispatch.sh))—zero SSH root keys are stored in GitHub Secrets.
- **Stage 1 Canary (`tg-dirl --upgrade-fleet --stage canary`):** Upgrades `1` (or `2`) healthy Tier-2 worker node first while Main & remaining workers stay untouched on `N-1`, validating `/healthz`, commit SHA, **`10s` anti-crash-loop soak**, HTTPS TLS, and Main cluster overview visibility. Failures restore `.bak` and trip the **Circuit Breaker**.
- **Stage 2 Main Self-Updater ([deploy/scripts/update-main.sh](deploy/scripts/update-main.sh)):** Snapshots the healthy running binary to `.last-good`, swaps `latest`, checks local `/healthz` up to **`45s`** (commit + readiness), runs an **`8s` soak gate**, verifies `https://play.hxdev.in/api/public/status`, and **auto-rolls back to `.last-good`** on any fault.
- **Stage 3 Rolling Fleet & Tier-3 Standby:** Sequentially upgrades remaining Tier-2 -> Tier-1 nodes one at a time with `.bak` rollback, triggers optional Koyeb standby hooks, posts results to GitHub Step Summary & Telegram `OWNER_IDS`, and supports manual **`rollback_last_good`** dispatch or `AURORA_AUTO_DEPLOY=false` pause.
- **Autonomous Release Polling (`aurora-autoupdate.timer`, Default Always-On):** Standalone Main servers check `latest` `SHA256SUMS.txt` (~200 bytes) every `5m` via `aurora-update-main --poll` with zero external webhooks, runner registration, or CI SSH keys—downloading the binary ONLY when the SHA-256 hash differs, sharing `/run/aurora-update.lock` (`flock`), auto-skipping if `aurora-runner.service` is active, auto-rolling out to connected worker nodes in **50/50 health-gated waves** (`Wave 1` verified healthy before `Wave 2`; `AUTO_UPDATE_FLEET=true` by default), and auto-rolling back via `.last-good` on any failure.
- **Official Upstream or Private Cloned Fork (`GITHUB_REPO` / `GITHUB_TOKEN`):** Select **Official Upstream (`hashir-one/AuroraPlay`)** or your own public/private cloned fork during Setup (or later in `/ops` Settings). Main's `aurora-update-main` and fleet upgrader support authenticated GitHub Releases API downloads cleanly while streaming verified binaries over SSH without placing PATs onto worker nodes.

### 4. Client Distribution Automation (`cmd/deploy`)
[cmd/deploy](cmd/deploy) publishes signed client releases directly to Main's authenticated admin release upload endpoints using stealth `/sso/` auth (`SECRET_KEY`):
- Computes & verifies **SHA-256** checksums on upload.
- Mirrors binaries to **`LOG_CHANNEL`** so Telegram **`/app`** serves instantly.
- Updates the live **`/downloads`** release showcase, built-in client OTA updater manifest, optional Cloudflare cache purge, and Telegram owner/user announcements.

---

## Client & Platform Matrix

| Surface | Stack & Version | Highlights |
| :--- | :--- | :--- |
| **Web Studio & Download Hub** | Embedded Go HTML ([internal/web/](internal/web)) + React 19 / TypeScript / Vite ([internal/music/web_src/](internal/music/web_src)) | Public showcase ([play.hxdev.in](https://play.hxdev.in)), release hub ([play.hxdev.in/downloads](https://play.hxdev.in/downloads)), `/title/{id}` cross-platform hub, HTML5 Plyr player (`/watch/{token}` + `.m3u` + VLC/MX deep links), stealth `/ops`, and Music PWA ([play.hxdev.in/music/](https://play.hxdev.in/music/)). |
| **Windows Desktop** | C++20 / Qt 6 QML ([desktop/](desktop), **`v1.2.0`**) | `libmpv` hardware video + headless music engine, Windows WASAPI loopback 2048-point FFT 36-bar visualizer, FFmpeg `lavfi` 10-band EQ & Aurora Deep Bass DSP, WIC WebP decoder, offline downloader, **Obsidian Prism** icon, WiX MSI / NSIS / ZIP packaging, and MSI-first OTA updater. |
| **Android Mobile & TV** | Kotlin / Jetpack Compose ([android/](android), **`v1.2.0`**) | ExoPlayer `ClusterRangeDataSource`, HLS/DASH Live TV player + PiP, `Media3` background `AuroraMusicService` with in-pipeline biquad EQ & permissionless 36-bar FFT audio processors, offline video & music vaults, All-In-One splash overlay & **Obsidian Prism** icon, complete teardown exit handling, and built-in OTA updater. |
| **Telegram Bot** | Pure Go `gotd/td` ([internal/bot/](internal/bot)) | Direct `0–4 GB` file/batch link generation, `/search` catalog lookup, `/app` release delivery, signed `/admin` SSO access, and fleet/moderation controls. |

---

## Repository Layout

```text
AuroraPlay/
├── cmd/
│   ├── bot/         # Unified Main/Worker server binary (BOT_MODE=full | worker)
│   ├── music/       # Standalone Aurora Music Studio dev/sandbox server (:8095)
│   ├── addbots/     # Interactive BotFather + channel admin promoter CLI
│   └── deploy/      # Client release CLI for Android APK & Windows MSI/EXE/ZIP OTA
├── internal/
│   ├── bot/         # Telegram bot commands, media replies & /app publisher
│   ├── catalog/     # Archive channel indexer, filename scorer & TMDB sync
│   ├── config/      # Thread-safe env + DB/JSON runtime hot-patch configuration
│   ├── crypto/      # HMAC-SHA256 stateless URL/SSO tokens & AES-256-GCM encryption
│   ├── db/          # PostgreSQL (pgxpool SSL) migrations, profiles, leases & fleet state
│   ├── iptv/        # Live TV catalog & playlist sync
│   ├── music/       # BaRT Taste Radio, LRC lyrics, DSP & React 19 SPA bundle
│   ├── provisioner/ # Pure-Go SSH VPS provisioner, Caddy/systemd & rolling updater
│   ├── server/      # HTTP Range server, /watch, /downloads, /ops, RPC & REST APIs
│   ├── setup/       # Fresh VPS Web GUI Setup Wizard, DNS/GitHub/DB/Telegram preflight
│   ├── state/       # HeartbeatPusher, KeepAlivePinger, 3-Tier NodePool & BotPoolController
│   ├── stream/      # 1 MiB Telegram chunk fetcher, bounded prefetcher & LRU cache
│   ├── tg/          # gotd MTProto pool, runtime bot assignment & promoter service
│   └── web/         # Embedded home, downloads, setup, watch, admin & humor HTML templates
├── desktop/         # Qt 6 / QML / C++20 AuroraPlay Desktop + WiX/NSIS build scripts
├── android/         # Kotlin / Jetpack Compose AuroraPlay Android app
└── deploy/          # Ubuntu install.sh, CD updater scripts, Docker, systemd & Caddy configs
```

---

## Quick Setup & Development

### 1. 1-Line Fresh Ubuntu VPS Installer (Web GUI Setup Wizard)

Deploy the Main Coordinator on a clean Ubuntu server without installing Go or editing config files manually. The bootstrapper validates OS & hardware minimums, auto-provisions `/swapfile`, installs Caddy + Day-2 tools (`aurora-update-main`, `aurora-admin`), and starts a tokenized **Web GUI Setup Wizard** on your VPS IP.

#### VPS Requirements
| Requirement | Minimum | Recommended | Auto-Handled |
| :--- | :--- | :--- | :--- |
| **OS** | **Ubuntu 22.04 LTS** or **24.04 LTS** (`amd64` / `arm64`) | Ubuntu 24.04 LTS | Enforced at startup |
| **RAM** | **512 MiB** (`384 MiB` hard floor) | **1–2 GiB+** | `GOMEMLIMIT` auto-tuned (~75% RAM) |
| **Swap** | Auto-created if `< 512 MiB` | **2 GiB** (`/swapfile`) | Auto-created (`vm.swappiness=10`) when disk allows |
| **Free Disk (`/`)** | **1.0 GiB** free | **2.5 GiB+** (for swap + Local PostgreSQL) | Verified before install |
| **Network & DNS** | **Public IPv4**, TCP ports **`80` & `443`** open, **Non-Proxied Domain** (`A` record -> VPS IP, Cloudflare Proxy OFF / Grey Cloud) | Dedicated subdomain on Grey Cloud | Verified live in Step 1 before issuing HTTPS |

#### Run One Command on Your Fresh Ubuntu VPS
```bash
curl -fsSL https://raw.githubusercontent.com/hashir-one/AuroraPlay/main/deploy/scripts/install.sh | sudo bash
```

Optional installer flags (pass via `sudo bash -s -- ...`):
- **Use a Cloned / Private Fork for Updates & CI/CD:** `--repo <owner/repo> --token <github_pat>` *(can also be chosen later in Web GUI Step 1)*
- **Autonomous Polling Interval / Opt-Out:** `--poll-interval 5min` or `--no-auto-update` *(install timer on an existing VPS without re-running setup: `--install-poll`)*
- **Re-open Setup GUI Later:** `--reconfigure`
- **Cleanly Remove Services:** `--uninstall`

> [!IMPORTANT]
> Before completing Step 3 & Step 4 in the Web Setup Wizard:
> 1. Ensure **Inbound TCP ports `80` and `443`** are open in your cloud firewall / Security Group (so Caddy can issue automatic HTTPS certificates and serve `/healthz`).
> 2. Promote your primary `BOT_TOKEN` to **Administrator** inside your private `LOG_CHANNEL` so live `getChatMember` preflight verification passes cleanly.

Day-2 CLI helpers installed automatically on Ubuntu by `install.sh`:
- `aurora-admin` — mints a fresh one-time `/sso/<token>` login URL for `/ops` from SSH.
- `sudo aurora-update-main` — pulls & SHA-256 verifies `latest` updates from your configured `GITHUB_REPO` with `8s` soak check & `.last-good` rollback (also runs automatically every `5m` via `aurora-autoupdate.timer` with `--poll`).

Open the one-time `?token=...` URL printed in your terminal to complete the 4-step browser wizard:
1. **Domain & Updates Repo:** Confirms your VPS Public IPv4, verifies your **Non-Proxied Grey-Cloud domain**, sets admin credentials, and lets you track **Official Upstream (`hashir-one/AuroraPlay`)** or your own **Private/Public Cloned Fork** for CI/CD updates.
2. **Database:** Auto-install Local PostgreSQL on the same Ubuntu VPS (`auroraplay`) or connect an external `DATABASE_URL` (with live schema test).
3. **Telegram Core:** Enter `API_ID`, `API_HASH`, `BOT_TOKEN`, `LOG_CHANNEL`, and `OWNER_IDS` — verified live via Bot API `getMe` + `LOG_CHANNEL` Admin check.
4. **Launch & Expand Cluster:** Atomically configures `.env`, Caddy Automatic HTTPS, and `tg-dirl.service`, then opens **`/ops/onboarding`** via one-time SSO so you can immediately scale worker VPS nodes and pooled bots.

---

### 2. Local Development Prerequisites
- **Go 1.26+** ([go.mod](go.mod))
- **Telegram Credentials:** `API_ID` & `API_HASH` from [my.telegram.org](https://my.telegram.org), primary `BOT_TOKEN` (plus optional `MULTI_TOKENS` via `@BotFather`), and a private Telegram **Broadcast Channel** (`LOG_CHANNEL`) with all bots promoted to **Administrators**.
- **PostgreSQL (`DATABASE_URL`):** Recommended in production for multi-profile sync, catalog & Live TV state, Music history, Central Bot Pool leases, and VPS Fleet persistence (falls back to JSON/memory for local testing).

### 3. Clone & Run Main Coordinator (`BOT_MODE=full`)
```bash
git clone https://github.com/hashir-one/AuroraPlay.git
cd AuroraPlay
cp .env.example .env
# Edit API_ID, API_HASH, BOT_TOKEN, LOG_CHANNEL, OWNER_IDS, SECRET_KEY, and optional DATABASE_URL / MULTI_TOKENS
go run ./cmd/bot
```

### 4. Run Standalone Aurora Music Studio (Dev)
```bash
# Optional: rebuild embedded React 19 + TypeScript SPA
cd internal/music/web_src && npm ci && npm run build && cd ../../..

# Launches Music Studio on http://127.0.0.1:8095 (MemoryStore fallback when DATABASE_URL is unset)
go run ./cmd/music -addr 127.0.0.1:8095
```

### 5. Deploy Worker Nodes (Zero-Touch SSH, Koyeb Docker, or Compose)
- **Automated VPS Worker (Recommended):** Switch your worker subdomain (e.g. `worker1.example.com`) to Cloudflare **DNS Only (Grey Cloud)**, open `/ops` -> **Onboarding / VPS Fleet**, enter the server SSH details + role (`hybrid`, `stream_app`, or `standby`), and AuroraPlay provisions Caddy, TLS, swap, systemd, and bots automatically.
- **Koyeb 512 MB Standby Worker ([Dockerfile](Dockerfile)):** Set `BOT_MODE=worker`, `MIN_ANCHOR_BOTS=0` (or distinct `BOT_TOKEN`), identical `SECRET_KEY` & `LOG_CHANNEL`, `TG_FILE_POOL_SIZE=4`, `STREAM_PREFETCH_CHUNKS=2`, `MAX_INFLIGHT_CHUNKS_PER_WORKER=10`, `CHUNK_CACHE_MB=16`, and register the worker URL on Main (`KEEPALIVE_ENABLED=true`, `KEEPALIVE_INTERVAL_SEC=240`).
- **Local Compose:**
  ```bash
  docker compose up -d --build
  ```

### 6. Build Clients Locally & Publish to `/downloads`
```powershell
# Windows Desktop (Qt 6.8 MSVC + libmpv + WiX/NSIS -> dist/)
powershell -ExecutionPolicy Bypass -File .\desktop\packaging\build-desktop.ps1 -Version "1.2.0"

# Android Release APK & Unit Tests
$env:JAVA_HOME = "C:\Program Files\Android\Android Studio\jbr"
.\android\gradlew.bat -p android testDebugUnitTest assembleRelease

# Publish Android APK or Windows Desktop installers live to /downloads & OTA API
go run ./cmd/deploy -env .env.koyeb -build -notes "Release notes..."
go run ./cmd/deploy -env .env.koyeb -desktop -version "1.2.0" -notes "Release notes..."
```

---

## Bot Commands

- `/start` / `/help` — Usage guide, supported media types, and `0–4 GB` limit overview.
- `/search <query>` — Search indexed Movies & Series directly from Telegram.
- `/link` or `/link <1..25>` — Reply to a media message to generate a direct streaming link or batch up to `25` consecutive files.
- `/app` / `/download` — Fetch the latest AuroraPlay APK & Desktop release links.
- `/ping` — Check Telegram MTProto latency and active bot workers.
- `/filestats` — View Today, Yesterday, Last 7 Days, and All-Time transfer stats.
- `/admin` *(Owner only via `OWNER_IDS`)* — Generate a signed short-lived `/sso/{token}` link into `/ops`.
- `/stats` *(Owner only)* — Uptime, active streams, total bytes, user count, and cluster node health.
- `/setapp` *(Owner only)* — Publish a new Android release APK directly via Telegram reply.
- `/sync` *(Owner only)* — Trigger catalog or Live TV sync.
- `/ban <user_id>` / `/unban <user_id>` *(Owner only)* — Restrict or restore bot access.
- `/maintenance [on|off]` *(Owner only)* — Pause new links cleanly while active streams finish.
- `/broadcast` *(Owner only, requires `DATABASE_URL`)* — Broadcast a replied message to active bot users.
