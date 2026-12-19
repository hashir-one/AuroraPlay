#!/usr/bin/env bash
set -euo pipefail

# AuroraPlay 1-Line Fresh Ubuntu VPS Installer & Web GUI Bootstrapper
# Installs system prerequisites, swap, Caddy, Day-2 CLIs, and starts `tg-dirl --setup-ui`.

REPO="${GITHUB_REPO:-hashir-one/AuroraPlay}"
GH_TOKEN="${GITHUB_TOKEN:-}"
PORT="${PORT:-8080}"
DOMAIN_HINT=""
NO_SWAP=0
RECONFIGURE=0
FORCE_REINSTALL=0
UNINSTALL=0
LOCAL_BINARY=""
AUTO_UPDATE=1
POLL_INTERVAL="5min"
INSTALL_POLL=0

BIN_PATH="/usr/local/bin/tg-dirl"
ENV_DIR="/etc/tg-dirl"
ENV_PATH="${ENV_DIR}/tg-dirl.env"
TOKEN_PATH="${ENV_DIR}/setup.token"
DATA_DIR="/opt/tg-dirl/data"
SESS_DIR="${DATA_DIR}/sessions"
CADDYFILE="/etc/caddy/Caddyfile"
SETUP_UNIT="/etc/systemd/system/tg-dirl-setup.service"
MAIN_UNIT="/etc/systemd/system/tg-dirl.service"
AUTOUPDATE_SVC="/etc/systemd/system/aurora-autoupdate.service"
AUTOUPDATE_TIMER="/etc/systemd/system/aurora-autoupdate.timer"

usage() {
  cat <<'EOF'
Usage: install.sh [options]
  --repo <owner/repo>   GitHub repo for releases & updates (default: hashir-one/AuroraPlay)
  --token <pat>         GitHub PAT for private forked repos during bootstrap
  --port <port>         Local upstream HTTP port (default: 8080)
  --no-swap             Skip automatic /swapfile provisioning
  --reconfigure         Open Web Setup Wizard to update existing config cleanly
  --force-reinstall     Reinstall binary & setup even if /etc/tg-dirl/tg-dirl.env exists
  --binary <path>       Use an existing verified tg-dirl Linux binary instead of downloading
  --auto-update         Enable Jenkins-style autonomous polling auto-updates (default: on)
  --no-auto-update      Disable autonomous polling auto-update timer on install
  --poll-interval <dur> Systemd OnUnitActiveSec interval (default: 5min)
  --install-poll        Install/update aurora-update-main & poll timer on existing setup and exit
  --uninstall           Stop & remove AuroraPlay services and binaries cleanly
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --repo)
      REPO="${2:-}"
      shift 2
      ;;
    --token)
      GH_TOKEN="${2:-}"
      shift 2
      ;;
    --port)
      PORT="${2:-8080}"
      shift 2
      ;;
    --domain)
      DOMAIN_HINT="${2:-}"
      shift 2
      ;;
    --no-swap)
      NO_SWAP=1
      shift
      ;;
    --reconfigure)
      RECONFIGURE=1
      shift
      ;;
    --force-reinstall)
      FORCE_REINSTALL=1
      shift
      ;;
    --binary)
      LOCAL_BINARY="${2:-}"
      shift 2
      ;;
    --auto-update)
      AUTO_UPDATE=1
      shift
      ;;
    --no-auto-update)
      AUTO_UPDATE=0
      shift
      ;;
    --poll-interval)
      POLL_INTERVAL="${2:-5min}"
      shift 2
      ;;
    --install-poll)
      INSTALL_POLL=1
      shift
      ;;
    --uninstall)
      UNINSTALL=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "[err] Unknown option: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

if [ -z "$POLL_INTERVAL" ]; then
  echo "[err] --poll-interval cannot be empty." >&2
  exit 2
fi

if [ "$(id -u)" -ne 0 ]; then
  echo "[err] Please run as root (e.g. curl ... | sudo bash)." >&2
  exit 1
fi

if [ "$UNINSTALL" -eq 1 ]; then
  echo "[uninstall] Stopping AuroraPlay services..."
  for svc in aurora-autoupdate.timer aurora-autoupdate.service tg-dirl-setup.service tg-dirl.service aurora-runner.service; do
    systemctl disable --now "$svc" >/dev/null 2>&1 || true
    rm -f "/etc/systemd/system/${svc}"
  done
  rm -f "$BIN_PATH" "${BIN_PATH}.bak" "${BIN_PATH}.last-good" /usr/local/bin/aurora-update-main /usr/local/bin/aurora-admin /usr/local/bin/aurora-cd-dispatch "$TOKEN_PATH"
  systemctl daemon-reload >/dev/null 2>&1 || true
  echo "[uninstall] Services and binaries removed. (Data & config preserved under ${ENV_DIR} and /opt/tg-dirl)."
  exit 0
fi

install_updater_and_poll() {
  local workdir="${1:-}"
  local cleanup_dir=0
  if [ -z "$workdir" ]; then
    workdir="$(mktemp -d)"
    cleanup_dir=1
  fi

  local repo_eff="$REPO"
  local tok_eff="$GH_TOKEN"
  if [ -f "$ENV_PATH" ]; then
    local env_repo env_tok
    env_repo="$(awk -F= '/^GITHUB_REPO=/{print $2; exit}' "$ENV_PATH" 2>/dev/null | tr -d '[:space:]\r\"'\''' || true)"
    env_tok="$(awk -F= '/^GITHUB_TOKEN=/{print $2; exit}' "$ENV_PATH" 2>/dev/null | tr -d '[:space:]\r\"'\''' || true)"
    if [ "$repo_eff" = "hashir-one/AuroraPlay" ] && [ -n "$env_repo" ]; then
      repo_eff="$env_repo"
    fi
    if [ -z "$tok_eff" ] && [ -n "$env_tok" ]; then
      tok_eff="$env_tok"
    fi
  fi

  local raw_url="https://raw.githubusercontent.com/${repo_eff}/main/deploy/scripts/update-main.sh"
  if [ -n "$tok_eff" ]; then
    curl -fsSL --max-time 20 -H "Authorization: Bearer ${tok_eff}" -H "Accept: application/vnd.github.raw" "https://api.github.com/repos/${repo_eff}/contents/deploy/scripts/update-main.sh" -o "${workdir}/update-main.sh" 2>/dev/null || true
  else
    curl -fsSL --max-time 20 "$raw_url" -o "${workdir}/update-main.sh" 2>/dev/null || true
  fi
  if [ -s "${workdir}/update-main.sh" ]; then
    tr -d '\r' < "${workdir}/update-main.sh" > "${workdir}/update-main.lf"
    install -m 0755 "${workdir}/update-main.lf" /usr/local/bin/aurora-update-main
  elif [ "$INSTALL_POLL" -eq 1 ] && ! grep -q -- '--poll' /usr/local/bin/aurora-update-main 2>/dev/null; then
    [ "$cleanup_dir" -eq 1 ] && rm -rf "$workdir"
    echo "[err] Failed to download --poll-capable update-main.sh from ${repo_eff}." >&2
    return 1
  fi

  cat > "$AUTOUPDATE_SVC" <<EOF
[Unit]
Description=AuroraPlay Autonomous Release Poller (Jenkins-Style Self-Update)
After=network-online.target tg-dirl.service
Wants=network-online.target
ConditionPathExists=${ENV_PATH}

[Service]
Type=oneshot
ExecStart=/usr/local/bin/aurora-update-main --poll
EOF

  cat > "$AUTOUPDATE_TIMER" <<EOF
[Unit]
Description=AuroraPlay Periodic Release Poll Timer

[Timer]
OnBootSec=3min
OnUnitActiveSec=${POLL_INTERVAL}
RandomizedDelaySec=45s
Persistent=true
Unit=aurora-autoupdate.service

[Install]
WantedBy=timers.target
EOF

  systemctl daemon-reload >/dev/null 2>&1 || true
  if systemctl is-active --quiet aurora-runner.service 2>/dev/null; then
    echo "[poll] aurora-runner.service active — keeping aurora-autoupdate.timer disabled cleanly (CD-managed host)."
    systemctl disable --now aurora-autoupdate.timer >/dev/null 2>&1 || true
  elif [ "$AUTO_UPDATE" -eq 1 ]; then
    systemctl enable --now aurora-autoupdate.timer >/dev/null 2>&1 || true
  else
    systemctl disable --now aurora-autoupdate.timer >/dev/null 2>&1 || true
  fi

  [ "$cleanup_dir" -eq 1 ] && rm -rf "$workdir"
  return 0
}

if [ "$INSTALL_POLL" -eq 1 ]; then
  if ! command -v curl >/dev/null 2>&1; then
    echo "[err] curl is required for --install-poll." >&2
    exit 1
  fi
  install_updater_and_poll ""
  echo "[ok] Autonomous release polling configured (interval=${POLL_INTERVAL}, enabled=${AUTO_UPDATE})."
  echo "     Inspect status: systemctl status aurora-autoupdate.timer --no-pager"
  echo "     Live poll logs: journalctl -u aurora-autoupdate -n 30 --no-pager"
  exit 0
fi

# --- 1. OS & Hardware Preflight (Ubuntu Required) ---
if [ ! -f /etc/os-release ]; then
  echo "[err] Cannot detect OS (/etc/os-release missing). Ubuntu 22.04 LTS or 24.04 LTS is required." >&2
  exit 1
fi
# shellcheck disable=SC1091
source /etc/os-release
if [ "${ID:-}" != "ubuntu" ]; then
  echo "[err] Unsupported OS '${PRETTY_NAME:-${ID:-unknown}}'. AuroraPlay installer supports Ubuntu 22.04 LTS and 24.04 LTS." >&2
  exit 1
fi
case "${VERSION_ID:-}" in
  22.04|24.04) ;;
  *)
    echo "[warn] Ubuntu ${VERSION_ID:-unknown} detected (tested primary targets: 22.04 LTS & 24.04 LTS)."
    ;;
esac

RAW_ARCH="$(uname -m)"
case "$RAW_ARCH" in
  x86_64|amd64) GO_ARCH="amd64" ;;
  aarch64|arm64) GO_ARCH="arm64" ;;
  *)
    echo "[err] Unsupported CPU architecture: ${RAW_ARCH} (expected amd64 or arm64)." >&2
    exit 1
    ;;
esac

if ! [[ "$PORT" =~ ^[0-9]{2,5}$ ]] || [ "$PORT" -lt 1 ] || [ "$PORT" -gt 65535 ]; then
  echo "[err] Invalid --port: ${PORT}" >&2
  exit 2
fi

if [ -f "$ENV_PATH" ] && [ -s "$ENV_PATH" ] && [ "$RECONFIGURE" -ne 1 ] && [ "$FORCE_REINSTALL" -ne 1 ]; then
  echo "[info] Existing AuroraPlay configuration found at ${ENV_PATH}."
  echo "       Run with '--reconfigure' to launch the Web GUI Setup Wizard again, or run 'aurora-admin' for Ops SSO."
  exit 0
fi

RAM_MB="$(free -m | awk '/^Mem:/{print $2}')"
SWAP_MB="$(free -m | awk '/^Swap:/{print $2}')"
AVAIL_MB="$(df -Pm / | awk 'NR==2{print $4}')"

if [ "${RAM_MB:-0}" -lt 384 ]; then
  echo "[err] Insufficient RAM: ${RAM_MB:-0} MiB (AuroraPlay requires >= 512 MiB recommended, 384 MiB hard minimum)." >&2
  exit 1
fi
if [ "${RAM_MB:-0}" -lt 512 ]; then
  echo "[warn] Low physical RAM (${RAM_MB} MiB < 512 MiB recommended). Swap provisioning strongly advised."
fi
if [ "${AVAIL_MB:-0}" -lt 1024 ]; then
  echo "[err] Insufficient free root disk space on /: ${AVAIL_MB:-0} MiB (need >= 1024 MiB)." >&2
  exit 1
fi

echo "[preflight] OS=${PRETTY_NAME:-Ubuntu} Arch=${GO_ARCH} RAM=${RAM_MB}MiB Swap=${SWAP_MB}MiB DiskFree=${AVAIL_MB}MiB"

# --- 2. Swap Auto-Provisioning & Sysctl ---
mkdir -p "$SESS_DIR" "$ENV_DIR" /etc/caddy
chmod 755 /opt/tg-dirl "$DATA_DIR" "$SESS_DIR" "$ENV_DIR" /etc/caddy

if [ "$NO_SWAP" -eq 0 ] && [ "${SWAP_MB:-0}" -lt 512 ] && [ ! -f /swapfile ]; then
  if [ "$AVAIL_MB" -ge 2560 ]; then
    SWAP_SIZE=2048
    if [ "$AVAIL_MB" -lt 6144 ]; then
      SWAP_SIZE=1024
    fi
    echo "[swap] Creating ${SWAP_SIZE} MiB /swapfile..."
    fallocate -l "${SWAP_SIZE}M" /swapfile 2>/dev/null || dd if=/dev/zero of=/swapfile bs=1M count="$SWAP_SIZE" status=none
    chmod 600 /swapfile
    mkswap /swapfile >/dev/null
    swapon /swapfile
    grep -qE '^/swapfile[[:space:]]' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
    SWAP_MB="$SWAP_SIZE"
    echo "[ok] Swap active (${SWAP_MB} MiB)"
  else
    echo "[warn] Skipping /swapfile (${AVAIL_MB} MiB free < 2560 MiB safety margin)"
  fi
fi

cat > /etc/sysctl.d/99-auroraplay.conf <<'EOF'
vm.swappiness=10
net.core.somaxconn=4096
EOF
sysctl --system >/dev/null 2>&1 || sysctl -w vm.swappiness=10 >/dev/null 2>&1 || true

# --- 3. Dependencies, Reverse Proxy Conflict Hygiene & Caddy ---
for _web in nginx apache2 httpd; do
  if systemctl is-active --quiet "$_web" 2>/dev/null; then
    echo "[warn] Stopping conflicting ${_web}.service occupying ports 80/443..."
    systemctl disable --now "$_web" >/dev/null 2>&1 || systemctl stop "$_web" >/dev/null 2>&1 || true
  fi
done

wait_apt_lock() {
  local i=0
  while [ "$i" -lt 45 ]; do
    if command -v fuser >/dev/null 2>&1; then
      if ! fuser /var/lib/dpkg/lock-frontend /var/lib/apt/lists/lock >/dev/null 2>&1; then
        return 0
      fi
    else
      return 0
    fi
    [ "$i" -eq 0 ] && echo "[apt] Waiting for background unattended-upgrades / dpkg lock..."
    i=$((i + 1))
    sleep 1
  done
}

APT_OPTS=(-o Acquire::Retries=4 -o Acquire::ForceIPv4=true -o Acquire::http::Pipeline-Depth=0 -o Acquire::http::Timeout=20)
apt_resilient() {
  wait_apt_lock
  export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a NEEDRESTART_SUSPEND=1
  if ! apt-get "${APT_OPTS[@]}" update -qq; then
    for _f in /etc/apt/sources.list /etc/apt/sources.list.d/ubuntu.sources; do
      if [ -f "$_f" ] && grep -Eq '[a-z0-9-]+\.ec2\.archive\.ubuntu\.com' "$_f" 2>/dev/null; then
        sed -i -E 's#https?://[a-z0-9-]+\.ec2\.archive\.ubuntu\.com/ubuntu#http://archive.ubuntu.com/ubuntu#g' "$_f" || true
      fi
    done
    apt-get "${APT_OPTS[@]}" update -qq
  fi
  apt-get "${APT_OPTS[@]}" install -y -qq "$@"
}

install_caddy_static() {
  echo "[caddy] Installing Caddy static binary fallback..."
  local carch="amd64"
  [ "$GO_ARCH" = "arm64" ] && carch="arm64"
  local curl_tmp
  curl_tmp="$(mktemp -d /tmp/caddy_dl.XXXXXX)"
  local cver
  cver="$(curl -4 -fsSL --max-time 15 https://api.github.com/repos/caddyserver/caddy/releases/latest 2>/dev/null | sed -nE 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/p' | head -n1 || true)"
  cver="${cver:-v2.9.1}"
  local curl_url="https://github.com/caddyserver/caddy/releases/download/${cver}/caddy_${cver#v}_linux_${carch}.tar.gz"
  if curl -4 -fsSL --retry 3 --max-time 60 "$curl_url" -o "${curl_tmp}/caddy.tgz"; then
    tar -xzf "${curl_tmp}/caddy.tgz" -C "$curl_tmp" caddy
    install -m 0755 "${curl_tmp}/caddy" /usr/bin/caddy
    rm -rf "$curl_tmp"
    return 0
  fi
  rm -rf "$curl_tmp"
  return 1
}

MISSING_PKGS=()
[ -s /etc/ssl/certs/ca-certificates.crt ] || MISSING_PKGS+=(ca-certificates)
command -v curl >/dev/null 2>&1 || MISSING_PKGS+=(curl)
command -v openssl >/dev/null 2>&1 || MISSING_PKGS+=(openssl)
command -v ufw >/dev/null 2>&1 || MISSING_PKGS+=(ufw)
command -v python3 >/dev/null 2>&1 || MISSING_PKGS+=(python3)
NEED_CADDY_PKG=0
if ! command -v caddy >/dev/null 2>&1; then
  NEED_CADDY_PKG=1
  MISSING_PKGS+=(caddy)
fi

if [ "${#MISSING_PKGS[@]}" -gt 0 ]; then
  echo "[deps] Installing missing packages: ${MISSING_PKGS[*]}..."
  if ! apt_resilient "${MISSING_PKGS[@]}"; then
    if [ "$NEED_CADDY_PKG" -eq 1 ]; then
      # Retry base tools without caddy, then install Caddy via static release or Cloudsmith.
      BASE_ONLY=()
      for pkg in "${MISSING_PKGS[@]}"; do
        [ "$pkg" = "caddy" ] || BASE_ONLY+=("$pkg")
      done
      [ "${#BASE_ONLY[@]}" -eq 0 ] || apt_resilient "${BASE_ONLY[@]}"
      if ! install_caddy_static; then
        apt_resilient debian-keyring debian-archive-keyring apt-transport-https gnupg || true
        curl -4 -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg --yes
        curl -4 -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' > /etc/apt/sources.list.d/caddy-stable.list
        apt_resilient caddy
      fi
    else
      exit 1
    fi
  fi
fi
command -v caddy >/dev/null 2>&1 || { echo "[err] Failed to install Caddy." >&2; exit 1; }

if ! id -u caddy >/dev/null 2>&1; then
  groupadd --system caddy 2>/dev/null || true
  useradd --system --gid caddy --create-home --home-dir /var/lib/caddy --shell /usr/sbin/nologin caddy 2>/dev/null || true
fi
mkdir -p /var/lib/caddy /etc/caddy
chown -R caddy:caddy /var/lib/caddy /etc/caddy >/dev/null 2>&1 || true

if [ ! -f /etc/systemd/system/caddy.service ] && [ ! -f /lib/systemd/system/caddy.service ]; then
  cat > /etc/systemd/system/caddy.service <<'EOF'
[Unit]
Description=Caddy
Documentation=https://caddyserver.com/docs/
After=network-online.target
Wants=network-online.target

[Service]
Type=notify
User=caddy
Group=caddy
ExecStart=/usr/bin/caddy run --environ --config /etc/caddy/Caddyfile
ExecReload=/usr/bin/caddy reload --config /etc/caddy/Caddyfile --force
TimeoutStopSec=5s
LimitNOFILE=1048576
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_BIND_SERVICE
Restart=on-failure

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
fi

if command -v ufw >/dev/null 2>&1; then
  if ufw status 2>/dev/null | grep -qi "Status: active"; then
    ufw allow 22/tcp >/dev/null || true
    ufw allow 80/tcp >/dev/null || true
    ufw allow 443/tcp >/dev/null || true
    echo "[ufw] Allowed TCP 22, 80, 443"
  fi
fi

# --- 4. Download & Verify Static tg-dirl Binary + Day-2 Tools ---
TMPDIR="$(mktemp -d /tmp/aurora-install.XXXXXX)"
trap 'rm -rf "$TMPDIR"' EXIT

if [ -n "$LOCAL_BINARY" ]; then
  echo "[bin] Installing provided local binary (${LOCAL_BINARY})..."
  systemctl stop tg-dirl-setup.service >/dev/null 2>&1 || true
  systemctl stop tg-dirl.service >/dev/null 2>&1 || true
  install -m 0755 "$LOCAL_BINARY" "$BIN_PATH"
else
  ASSET="tg-dirl-linux-${GO_ARCH}"
  echo "[bin] Downloading ${ASSET} & SHA256SUMS.txt from ${REPO}@latest..."
  if [ -n "$GH_TOKEN" ]; then
    API_URL="https://api.github.com/repos/${REPO}/releases/tags/latest"
    curl -fsSL -H "Authorization: Bearer ${GH_TOKEN}" -H "Accept: application/vnd.github+json" "$API_URL" -o "${TMPDIR}/release.json"
    SUM_URL="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(next((a["url"] for a in d.get("assets",[]) if a.get("name")=="SHA256SUMS.txt"), ""))' "${TMPDIR}/release.json")"
    BIN_URL="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); n=sys.argv[2]; print(next((a["url"] for a in d.get("assets",[]) if a.get("name")==n), ""))' "${TMPDIR}/release.json" "$ASSET")"
    [ -n "$SUM_URL" ] && [ -n "$BIN_URL" ] || { echo "[err] Missing ${ASSET} or SHA256SUMS.txt in ${REPO}@latest" >&2; exit 1; }
    curl -fsSL -H "Authorization: Bearer ${GH_TOKEN}" -H "Accept: application/octet-stream" "$SUM_URL" -o "${TMPDIR}/SHA256SUMS.txt"
    curl -fsSL -H "Authorization: Bearer ${GH_TOKEN}" -H "Accept: application/octet-stream" "$BIN_URL" -o "${TMPDIR}/${ASSET}"
  else
    REL_BASE="https://github.com/${REPO}/releases/download/latest"
    curl -fsSL --retry 3 --connect-timeout 10 "${REL_BASE}/SHA256SUMS.txt" -o "${TMPDIR}/SHA256SUMS.txt"
    curl -fsSL --retry 3 --connect-timeout 15 --max-time 180 "${REL_BASE}/${ASSET}" -o "${TMPDIR}/${ASSET}"
  fi
  (cd "$TMPDIR" && grep -E "[[:space:]]${ASSET}\$" SHA256SUMS.txt | sha256sum -c -)
  systemctl stop tg-dirl-setup.service >/dev/null 2>&1 || true
  systemctl stop tg-dirl.service >/dev/null 2>&1 || true
  install -m 0755 "${TMPDIR}/${ASSET}" "$BIN_PATH"
fi

# Install Day-2 helpers: aurora-update-main, aurora-autoupdate timer & aurora-admin
install_updater_and_poll "$TMPDIR"

cat > /usr/local/bin/aurora-admin <<EOF
#!/usr/bin/env bash
exec ${BIN_PATH} --env ${ENV_PATH} --admin-sso "\$@"
EOF
chmod 0755 /usr/local/bin/aurora-admin

# --- 5. Configure Ephemeral Setup UI & Reverse Proxy ---
SETUP_TOKEN="$(openssl rand -hex 20)"
umask 077
printf '%s\n' "$SETUP_TOKEN" > "$TOKEN_PATH"
chmod 0600 "$TOKEN_PATH"
umask 022

cat > "$CADDYFILE" <<EOF
:80 {
	reverse_proxy 127.0.0.1:${PORT} {
		flush_interval -1
	}
}
EOF

systemctl stop tg-dirl.service >/dev/null 2>&1 || true
cat > "$SETUP_UNIT" <<EOF
[Unit]
Description=AuroraPlay Web Setup Wizard (Temporary)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
KillMode=process
ExecStart=${BIN_PATH} --setup-ui --setup-listen 127.0.0.1:${PORT} --setup-token-file ${TOKEN_PATH} --setup-env-out ${ENV_PATH}
Restart=always
RestartSec=2

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload >/dev/null 2>&1
systemctl enable --now tg-dirl-setup.service >/dev/null 2>&1
systemctl enable caddy >/dev/null 2>&1 || true
systemctl restart caddy >/dev/null 2>&1

ok_health=0
for _i in $(seq 1 20); do
  if curl -fsS --max-time 2 "http://127.0.0.1:${PORT}/healthz" >/dev/null 2>&1; then
    ok_health=1
    break
  fi
  sleep 1
done
if [ "$ok_health" -ne 1 ]; then
  journalctl -u tg-dirl-setup.service -n 25 --no-pager >&2 || true
  echo "[err] tg-dirl-setup.service failed local health check." >&2
  exit 1
fi

PUBLIC_IP=""
for ep in "https://api.ipify.org" "https://ifconfig.me/ip" "https://ipv4.icanhazip.com"; do
  cand="$(curl -4 -fsS --max-time 3 "$ep" 2>/dev/null | tr -d '[:space:]' || true)"
  if [[ "$cand" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    PUBLIC_IP="$cand"
    break
  fi
done
PUBLIC_IP="${PUBLIC_IP:-<YOUR_VPS_IP>}"

echo ""
echo "========================================================================"
echo " AuroraPlay Setup Wizard is READY!"
echo "========================================================================"
echo " OS / Arch : ${PRETTY_NAME:-Ubuntu} (${GO_ARCH})"
echo " RAM / Swap: ${RAM_MB} MiB RAM | ${SWAP_MB} MiB Swap | ${AVAIL_MB} MiB Disk Free"
echo " Public IP : ${PUBLIC_IP}"
echo " Repo      : ${REPO}"
if [ "$AUTO_UPDATE" -eq 1 ]; then
echo " Auto-Poll : Every ${POLL_INTERVAL} (Jenkins-style SHA check via aurora-autoupdate.timer)"
else
echo " Auto-Poll : Disabled (--no-auto-update)"
fi
echo ""
echo " Open this one-time tokenized Setup URL in your browser:"
echo "   http://${PUBLIC_IP}/?token=${SETUP_TOKEN}"
if [ -n "$DOMAIN_HINT" ]; then
echo " (Once DNS ${DOMAIN_HINT} -> ${PUBLIC_IP} is ready, Setup will enable HTTPS.)"
fi
echo ""
echo " Requirements before clicking Verify in browser:"
echo "  1. Open TCP ports 80 and 443 in your cloud firewall / Security Group"
echo "  2. Point a Non-Proxied domain A record (Grey Cloud) -> ${PUBLIC_IP}"
echo "========================================================================"
echo ""
