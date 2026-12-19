# AuroraPlay (`tg-dirl`) — All-In-One Streaming Studio & Ecosystem

[![CI](https://github.com/hashir-one/TG-DIRL/actions/workflows/ci.yml/badge.svg)](https://github.com/hashir-one/TG-DIRL/actions/workflows/ci.yml)

> **Architecture & Operations Reference:** See [ARCHITECTURE.md](ARCHITECTURE.md) for the deeper internal module map, 3-tier VPS + Koyeb cluster topology, GitHub Actions CI/CD pipelines, and Day-2 fleet operations.

**AuroraPlay** has evolved from a Telegram link generator into a unified **All-In-One Streaming Studio** uniting **Movies, Series, Live TV, and Hi-Res Aurora Music** behind one Go control plane, a single cross-platform account & multi-profile identity (`X-Profile-Id`), and native **Web, Windows Desktop (`v1.2.0`), Android (`v1.2.0`), and Telegram Bot** experiences.

---

## Core Idea & Ecosystem Pillars

Instead of separate tools and logins, one backend powers every surface seamlessly:

1. **Movies & Series (`internal/catalog/`, `internal/stream/`):**
   - Automated Telegram archive indexing (`LOG_CHANNEL` + custom `tg_catalog_sources`), filename normalization, multi-edition quality scoring, and TMDB metadata enrichment.
   - Public `/title/{id}` showcase hubs, `/api/public/search`, watch progress resume sync across devices, and direct chunked offline downloads.
2. **Live TV (`internal/iptv/`):**
   - PostgreSQL-backed `iptv-org` channel synchronization, category curation, admin channel management, and adaptive HLS/DASH playback with PiP support.
3. **Aurora Music Studio (`internal/music/`, `cmd/music/`, `/music/`):**
   - Unified Go audio service featuring two-step **Spotify-style Taste Onboarding**, BaRT personalized **Taste Radio** (`mode=search` and `mode=radio` with 30-second engagement telemetry & early-skip retuning), synced LRC lyrics, multi-source CDN/Go-Range-Proxy failover, libraries/playlists/insights analytics, **10-Band EQ + Aurora Deep Bass Mode**, and a **36-bar real-time FFT spectrum visualizer**.
4. **3-Tier Elastic Telegram Delivery Cluster (`cmd/bot`, `internal/tg/`, `internal/state/`, `internal/provisioner/`):**
   - Pure-Go MTProto (`gotd/td`) workers stream **0–4 GB** Telegram media with `1 MiB` aligned `upload.getFile` chunk reads, RFC 9110 `Range` (`206 Partial Content`), bounded sliding-window prefetching (`STREAM_PREFETCH_CHUNKS`), multi-bot striping (`BOT_TOKEN` + `MULTI_TOKENS`), and **zero database calls on chunk reads**.
   - Managed from `/ops` (stealth `/admin` SSO) with real-time bandwidth telemetry, Central Bot Pool leases (`cluster_bot_tokens`), a **Zero-Touch Bot + SSH VPS Onboarding Wizard**, dynamic decoy/humor pages (`humor.html`) on restricted probes, and 1-click GitHub Releases rolling fleet updates.

---

## Client & Platform Matrix

| Surface | Stack & Version | Highlights |
| :--- | :--- | :--- |
| **Web Studio & Download Hub** | Embedded Go HTML (`internal/web/`) + React 19 / TypeScript / Vite SPA (`internal/music/web_src/`) | Public showcase (`/`), dedicated release center (`/downloads`), `/title/{id}` hub, HTML5 Plyr player (`/watch/{token}` + `.m3u` + VLC/MX deep links), and responsive `/music/` PWA. |
| **Windows Desktop** | C++20 / Qt 6 QML (`desktop/`, **`v1.2.0`**) | `libmpv` hardware-accelerated video + headless audio engine, Windows WASAPI loopback 2048-point FFT 36-bar visualizer, FFmpeg `lavfi` 10-band EQ & Aurora Deep Bass DSP, WIC WebP artwork fallback, multi-worker downloader, **Obsidian Prism** branding, WiX MSI / NSIS / ZIP packaging, and MSI-first OTA updater. |
| **Android Mobile & TV** | Kotlin / Jetpack Compose (`android/`, **`v1.2.0`**) | ExoPlayer `ClusterRangeDataSource`, HLS/DASH Live TV player + PiP, `Media3` background `AuroraMusicService` with in-pipeline biquad EQ & permissionless 36-bar FFT audio processors, offline video & music vaults, All-In-One splash screen & **Obsidian Prism** icon, clean teardown exit handling, and in-app OTA updater (`/api/app/info`). |
| **Telegram Bot** | Pure Go `gotd/td` (`internal/bot/`) | Direct media link/batch generation, `/search` catalog lookup, `/app` release delivery, unified sign-in/SSO linking, and owner fleet/moderation commands. |

---

## Repository Layout

```text
TG-DIRL/
├── cmd/
│   ├── bot/         # Main unified server & worker binary (BOT_MODE=full | worker)
│   ├── music/       # Standalone Aurora Music Studio dev/sandbox server (:8095)
│   ├── addbots/     # Interactive BotFather + channel admin promoter CLI
│   └── deploy/      # Automated Android APK & Windows MSI/EXE/ZIP release uploader
├── internal/
│   ├── bot/         # Telegram bot command & media handlers
│   ├── catalog/     # Archive indexer, parser, TMDB sync & library metadata
│   ├── config/      # Thread-safe env + DB/JSON runtime hot-patch configuration
│   ├── crypto/      # HMAC-SHA256 stateless URL/SSO tokens & AES-256-GCM secrets
│   ├── db/          # PostgreSQL (pgxpool SSL) schema, profiles, stats & leases
│   ├── iptv/        # Live TV catalog & playlist ingestion
│   ├── music/       # Go Music recommendation/DSP API + embedded React SPA
│   ├── provisioner/ # Pure-Go SSH VPS provisioner, Caddy/systemd & GitHub updater
│   ├── server/      # HTTP streaming, /watch, /downloads, /ops & /api/{app,music}/*
│   ├── state/       # Metrics, cluster tiers, keep-alive & bot pool controller
│   ├── stream/      # 1 MiB Telegram chunk fetcher, prefetcher & LRU chunk cache
│   └── web/         # home.html, downloads.html, title.html, watch.html, humor.html
├── desktop/         # Qt 6 / QML / C++20 AuroraPlay Desktop app + WiX/NSIS packaging
├── android/         # Kotlin / Jetpack Compose AuroraPlay Android app
└── deploy/          # Docker, systemd, Caddy, Nginx & update-main.sh configs
```

---

## Quick Setup & Development

### 1. Prerequisites
- **Go 1.26+** (`go.mod`)
- **Telegram Credentials:** `API_ID` & `API_HASH` from [my.telegram.org](https://my.telegram.org), a primary `BOT_TOKEN` (plus optional `MULTI_TOKENS` from `@BotFather`), and a private Telegram **Broadcast Channel** (`LOG_CHANNEL`) where all bots are **Administrators**.
- **PostgreSQL (`DATABASE_URL`, optional for local testing):** Required in production for unified profiles, catalog persistence, music taste history, broadcasts, and cluster state (falls back cleanly to local JSON / memory storage when unset).

### 2. Run Main Server (`BOT_MODE=full`)
```bash
cp .env.example .env
# Configure API_ID, API_HASH, BOT_TOKEN, LOG_CHANNEL, OWNER_IDS, SECRET_KEY, and optional MULTI_TOKENS / DATABASE_URL
go run ./cmd/bot
```

### 3. Run Standalone Aurora Music Studio & Web UI (Dev)
```bash
# Optional: rebuild embedded Music SPA bundle (React 19 + Vite)
cd internal/music/web_src && npm ci && npm run build && cd ../../..

# Starts standalone Music Studio on http://127.0.0.1:8095 (uses MemoryStore if DATABASE_URL is unset)
go run ./cmd/music -addr 127.0.0.1:8095
```

### 4. Deploy Worker Nodes on Koyeb (Docker) or Compose
Scale HTTP streaming throughput across worker containers (`BOT_MODE=worker`) + your coordinator VPS:
1. Build from root [Dockerfile](Dockerfile) with **`BOT_MODE=worker`**, matching **`SECRET_KEY` and `LOG_CHANNEL`**, distinct **`BOT_TOKEN`** (promoted in `LOG_CHANNEL`), distinct **`NODE_ID`**, and optional **`DATABASE_URL`** over SSL. (Set `STREAM_APP_ONLY=true` on dedicated Tier-1 app-streaming nodes.)
2. On 512 MB containers: `TG_FILE_POOL_SIZE=4`, `STREAM_PREFETCH_CHUNKS=2`, `MAX_INFLIGHT_CHUNKS_PER_WORKER=10`, `CHUNK_CACHE_MB=16`.
3. Register `WORKER_NODES` and `WORKER_ROUTING_MODE=split` (or `redirect` / `mirror`) on Main (`KEEPALIVE_ENABLED=true` keeps remote containers warm).
4. Or run locally with Docker Compose:
   ```bash
   docker compose up -d --build
   ```

### 5. Build Desktop & Android Clients
```powershell
# Windows Desktop (Qt 6.8 MSVC + libmpv + WiX/NSIS -> dist/)
powershell -ExecutionPolicy Bypass -File .\desktop\packaging\build-desktop.ps1 -Version "1.2.0"

# Android Release APK & Unit Tests
$env:JAVA_HOME = "C:\Program Files\Android\Android Studio\jbr"
.\android\gradlew.bat -p android testDebugUnitTest assembleRelease
```

### 6. Publish Releases to `/downloads` & In-App OTA
```powershell
# Android APK -> /ops/api/app-release, /downloads, /api/app/info & Telegram /app
go run ./cmd/deploy -env .env.koyeb -build -notes "Release notes..."

# Windows Desktop (.msi, .exe, .zip) -> /ops/api/desktop-release
go run ./cmd/deploy -env .env.koyeb -desktop -version "1.2.0" -notes "Release notes..."
```

---

## Bot Commands

- `/start` / `/help` — Overview, streaming usage guide, and max file size (`4 GB`).
- `/search <query>` — Search indexed Movies & Series directly from Telegram.
- `/link` or `/link <1..25>` — Reply to media in chat to generate a direct HTTP link or batch up to `25` consecutive files.
- `/app` / `/download` — Fetch the latest AuroraPlay client packages and links.
- `/ping` — Telegram MTProto latency and active worker count.
- `/filestats` — Today, Yesterday, Last 7 Days, and All-Time transfer stats.
- `/admin` *(Owner only via `OWNER_IDS`)* — Generates a short-lived signed 1-click SSO link into `/ops`.
- `/stats` *(Owner only)* — Uptime, active streams, total bytes, user count, and node health.
- `/setapp` *(Owner only)* — Reply to an APK or publish APK metadata directly to the app release channel.
- `/sync` *(Owner only)* — Trigger catalog / Live TV synchronization.
- `/ban <user_id>` / `/unban <user_id>` *(Owner only)* — Manage user access.
- `/maintenance [on|off]` *(Owner only)* — Toggle maintenance mode cleanly while active streams finish.
- `/broadcast` *(Owner only, requires `DATABASE_URL`)* — Reply to any message to broadcast to active bot users.
