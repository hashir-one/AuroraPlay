#!/usr/bin/env bash
set -euo pipefail

# Safely updates the AuroraPlay Main binary (/usr/local/bin/tg-dirl) from GitHub Releases `latest`
# with SHA256SUMS verification, local /healthz smoke test, and automatic rollback on failure.

REPO="${GITHUB_REPO:-hashir-one/tg-dirl}"
SERVICE_NAME="${SERVICE_NAME:-tg-dirl.service}"
BIN_PATH="${BIN_PATH:-/usr/local/bin/tg-dirl}"
BACKUP_PATH="${BIN_PATH}.bak"
PORT="${PORT:-8080}"
FORCE="${1:-}"

if [ -f /etc/tg-dirl/tg-dirl.env ]; then
  PORT_FROM_ENV="$(grep -E '^PORT=' /etc/tg-dirl/tg-dirl.env | tail -n 1 | cut -d= -f2- | tr -d '[:space:]"'\''' || true)"
  if [ -n "$PORT_FROM_ENV" ]; then
    PORT="$PORT_FROM_ENV"
  fi
fi

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) GO_ARCH="amd64" ;;
  aarch64|arm64) GO_ARCH="arm64" ;;
  *)
    echo "Unsupported architecture: $ARCH" >&2
    exit 1
    ;;
esac

ASSET="tg-dirl-linux-${GO_ARCH}"
BASE_URL="https://github.com/${REPO}/releases/download/latest"

TMPDIR="$(mktemp -d /tmp/aurora-main-update.XXXXXX)"
trap 'rm -rf "$TMPDIR"' EXIT

echo "[1/5] Fetching checksums & release asset (${ASSET}) from ${REPO}@latest..."
curl -fsSL --connect-timeout 10 --max-time 60 "${BASE_URL}/SHA256SUMS.txt" -o "${TMPDIR}/SHA256SUMS.txt"
curl -fsSL --connect-timeout 10 --max-time 180 "${BASE_URL}/${ASSET}" -o "${TMPDIR}/${ASSET}"

echo "[2/5] Verifying SHA-256 checksum..."
(cd "$TMPDIR" && grep -E "[[:space:]]${ASSET}\$" SHA256SUMS.txt | sha256sum -c -)

if [ "$FORCE" != "--force" ] && [ -x "$BIN_PATH" ]; then
  NEW_SHA="$(sha256sum "${TMPDIR}/${ASSET}" | awk '{print $1}')"
  CUR_SHA="$(sha256sum "$BIN_PATH" | awk '{print $1}')"
  if [ "$NEW_SHA" = "$CUR_SHA" ]; then
    echo "Already running the exact latest release binary (${CUR_SHA}). Pass --force to reinstall."
    exit 0
  fi
fi

echo "[3/5] Backing up current binary and installing update..."
if [ -f "$BIN_PATH" ]; then
  cp -f "$BIN_PATH" "$BACKUP_PATH"
fi
systemctl stop "$SERVICE_NAME" || true
install -m 0755 "${TMPDIR}/${ASSET}" "$BIN_PATH"

echo "[4/5] Starting ${SERVICE_NAME}..."
systemctl start "$SERVICE_NAME"

echo "[5/5] Verifying local http://127.0.0.1:${PORT}/healthz (up to 20s)..."
for i in $(seq 1 20); do
  if BODY="$(curl -fsS --max-time 2 "http://127.0.0.1:${PORT}/healthz" 2>/dev/null)"; then
    if echo "$BODY" | grep -q '"status":"ok"'; then
      echo "SUCCESS! ${SERVICE_NAME} healthy:"
      echo "$BODY"
      exit 0
    fi
  fi
  sleep 1
done

echo "ERROR: ${SERVICE_NAME} failed health check after 20s — rolling back to ${BACKUP_PATH}!" >&2
if [ -f "$BACKUP_PATH" ]; then
  systemctl stop "$SERVICE_NAME" || true
  mv -f "$BACKUP_PATH" "$BIN_PATH"
  chmod 0755 "$BIN_PATH"
  systemctl start "$SERVICE_NAME" || true
fi
journalctl -u "$SERVICE_NAME" -n 30 --no-pager >&2 || true
exit 1
