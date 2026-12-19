#!/usr/bin/env bash
set -euo pipefail

# Safely updates the AuroraPlay Main binary (/usr/local/bin/tg-dirl) from GitHub Releases `latest`
# with CDN retries, SHA256SUMS verification, healthy-only .last-good preservation,
# 45s /healthz + commit match, 8s anti-crash-loop soak check, and automatic rollback.

REPO="${GITHUB_REPO:-}"
TOKEN="${GITHUB_TOKEN:-${GITHUB_PAT:-}}"
SERVICE_NAME="${SERVICE_NAME:-tg-dirl.service}"
BIN_PATH="${BIN_PATH:-/usr/local/bin/tg-dirl}"
BACKUP_PATH="${BIN_PATH}.bak"
LAST_GOOD_PATH="${BIN_PATH}.last-good"
PORT="${PORT:-8080}"
ENV_FILE="${ENV_FILE:-/etc/tg-dirl/tg-dirl.env}"

read_env_val() {
  local key="$1"
  [ -f "$ENV_FILE" ] || return 0
  grep -E "^${key}=" "$ENV_FILE" 2>/dev/null | tail -n 1 | cut -d= -f2- | tr -d '[:space:]"'\''' || true
}

FORCE=""
EXPECTED_COMMIT=""
DOWNLOAD_ONLY_PATH=""
ROLLBACK_MODE=0
UPGRADE_FLEET=0
FLEET_STRICT=0
SOAK_SECONDS="${SOAK_SECONDS:-8}"
HEALTH_WAIT_SECONDS="${HEALTH_WAIT_SECONDS:-45}"

usage() {
  cat <<'EOF'
Usage: aurora-update-main [options]
  --commit <sha>           Verify /healthz commit matches <sha> after restart
  --force                  Reinstall even if SHA-256 already matches running binary
  --download-only <path>   Download & SHA-256 verify binary to <path> without touching live service
  --rollback               Restore /usr/local/bin/tg-dirl.last-good (or .bak) and verify health
  --upgrade-fleet          Run tg-dirl --upgrade-fleet cleanly after Main soak passes
  --fleet-strict           Fail if any registered worker fails (including pre-errored nodes)
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --force)
      FORCE="--force"
      shift
      ;;
    --commit)
      EXPECTED_COMMIT="${2:-}"
      if [[ ! "$EXPECTED_COMMIT" =~ ^[0-9a-fA-F]{7,40}$ ]]; then
        echo "Invalid --commit SHA: $EXPECTED_COMMIT" >&2
        exit 2
      fi
      shift 2
      ;;
    --download-only)
      DOWNLOAD_ONLY_PATH="${2:-}"
      if [ -z "$DOWNLOAD_ONLY_PATH" ]; then
        echo "--download-only requires a destination path" >&2
        exit 2
      fi
      shift 2
      ;;
    --rollback)
      ROLLBACK_MODE=1
      shift
      ;;
    --upgrade-fleet)
      UPGRADE_FLEET=1
      shift
      ;;
    --fleet-strict)
      FLEET_STRICT=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

PORT_FROM_ENV="$(read_env_val PORT)"
if [ -n "$PORT_FROM_ENV" ]; then
  PORT="$PORT_FROM_ENV"
fi
if [ -z "$REPO" ]; then
  REPO="$(read_env_val GITHUB_REPO)"
fi
if [ -z "$REPO" ]; then
  REPO="$(read_env_val AURORA_GITHUB_REPO)"
fi
if [ -z "$REPO" ]; then
  REPO="hashir-one/AuroraPlay"
fi
if [ -z "$TOKEN" ]; then
  TOKEN="$(read_env_val GITHUB_TOKEN)"
fi
if [ -z "$TOKEN" ]; then
  TOKEN="$(read_env_val GITHUB_PAT)"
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

check_healthz_payload() {
  local body="$1"
  local want_commit="${2:-}"
  local min_uptime="${3:-0}"
  if command -v python3 >/dev/null 2>&1; then
    python3 - "$body" "$want_commit" "$min_uptime" <<'PY'
import json, sys
body, want_commit, min_up = sys.argv[1], sys.argv[2].strip().lower(), int(sys.argv[3])
try:
    d = json.loads(body)
except Exception as exc:
    print(f"invalid_json:{exc}")
    sys.exit(1)
if d.get("status") != "ok":
    print(f"status={d.get('status')}")
    sys.exit(1)
if d.get("ready") is False:
    print("ready=false")
    sys.exit(1)
mode = str(d.get("mode", "")).lower()
if mode == "full" and int(d.get("bot_ready", 0)) < 1:
    print("bot_ready=0")
    sys.exit(1)
up = int(d.get("uptime_sec", 0))
if min_up > 0 and up < min_up:
    print(f"uptime_sec={up}<{min_up}")
    sys.exit(1)
if want_commit:
    got = str(d.get("commit", "")).strip().lower()
    if not got or (not got.startswith(want_commit) and not want_commit.startswith(got)):
        print(f"commit={got}!=want:{want_commit}")
        sys.exit(1)
print("ok")
PY
    return $?
  fi
  echo "$body" | grep -q '"status":"ok"' || return 1
  if [ -n "$want_commit" ]; then
    echo "$body" | grep -qi "\"commit\":\"${want_commit}" || return 1
  fi
  return 0
}

wait_healthy() {
  local timeout_sec="$1"
  local want_commit="${2:-}"
  local min_uptime="${3:-0}"
  local last_diag="no response"
  for _ in $(seq 1 "$timeout_sec"); do
    if BODY="$(curl -fsS --max-time 3 "http://127.0.0.1:${PORT}/healthz" 2>/dev/null)"; then
      local diag
      if diag="$(check_healthz_payload "$BODY" "$want_commit" "$min_uptime")"; then
        HEALTH_BODY="$BODY"
        return 0
      fi
      last_diag="$diag"
    fi
    sleep 1
  done
  HEALTH_FAIL_REASON="$last_diag"
  return 1
}

rollback_main() {
  local reason="$1"
  echo "ERROR: ${SERVICE_NAME} failed health gate (${reason}) — dumping recent logs:" >&2
  journalctl -u "$SERVICE_NAME" -n 40 --no-pager >&2 || true

  local restore_src=""
  if [ -x "$LAST_GOOD_PATH" ]; then
    restore_src="$LAST_GOOD_PATH"
  elif [ -x "$BACKUP_PATH" ]; then
    restore_src="$BACKUP_PATH"
  fi

  if [ -z "$restore_src" ]; then
    echo "CRITICAL: No rollback binary found at ${LAST_GOOD_PATH} or ${BACKUP_PATH}!" >&2
    exit 1
  fi

  echo "Rolling back ${BIN_PATH} <- ${restore_src}..." >&2
  systemctl stop "$SERVICE_NAME" || true
  cp -f "$restore_src" "$BIN_PATH"
  chmod 0755 "$BIN_PATH"
  systemctl start "$SERVICE_NAME" || true

  if wait_healthy 30 "" 0; then
    echo "ROLLBACK COMPLETE! Service restored to N-1 binary: ${HEALTH_BODY}" >&2
  else
    echo "CRITICAL: Restored N-1 binary still did not become healthy (${HEALTH_FAIL_REASON:-unknown})!" >&2
  fi
  exit 1
}

if [ "$ROLLBACK_MODE" -eq 1 ]; then
  echo "[rollback] Restoring previous known-good binary..."
  restore_src=""
  if [ -x "$LAST_GOOD_PATH" ]; then
    restore_src="$LAST_GOOD_PATH"
  elif [ -x "$BACKUP_PATH" ]; then
    restore_src="$BACKUP_PATH"
  else
    echo "No backup binary available at ${LAST_GOOD_PATH} or ${BACKUP_PATH}" >&2
    exit 1
  fi
  systemctl stop "$SERVICE_NAME" || true
  cp -f "$restore_src" "$BIN_PATH"
  chmod 0755 "$BIN_PATH"
  systemctl start "$SERVICE_NAME"
  if ! wait_healthy "$HEALTH_WAIT_SECONDS" "" 0; then
    journalctl -u "$SERVICE_NAME" -n 40 --no-pager >&2 || true
    echo "Rollback health check failed (${HEALTH_FAIL_REASON:-unknown})" >&2
    exit 1
  fi
  sleep "$SOAK_SECONDS"
  if ! systemctl is-active --quiet "$SERVICE_NAME" || ! wait_healthy 5 "" 6; then
    echo "Rollback soak verification failed (${HEALTH_FAIL_REASON:-unknown})" >&2
    exit 1
  fi
  echo "ROLLBACK VERIFIED HEALTHY: ${HEALTH_BODY}"
  exit 0
fi

ASSET="tg-dirl-linux-${GO_ARCH}"
BASE_URL="https://github.com/${REPO}/releases/download/latest"

TMPDIR="$(mktemp -d /tmp/aurora-main-update.XXXXXX)"
trap 'rm -rf "$TMPDIR"' EXIT

download_with_retry() {
  local url="$1"
  local dest="$2"
  local max_time="$3"
  local accept_hdr="${4:-application/octet-stream}"
  local hdrs=()
  if [ -n "$TOKEN" ]; then
    hdrs+=(-H "Authorization: Bearer ${TOKEN}")
  fi
  if [ -n "$accept_hdr" ]; then
    hdrs+=(-H "Accept: ${accept_hdr}")
  fi
  for attempt in 1 2 3; do
    if curl -fsSL --connect-timeout 10 --max-time "$max_time" "${hdrs[@]}" "$url" -o "$dest"; then
      return 0
    fi
    if [ "$attempt" -lt 3 ]; then
      echo "Download attempt ${attempt} failed for ${url}; retrying in 5s..." >&2
      sleep 5
    fi
  done
  return 1
}

echo "[1/6] Fetching checksums & release asset (${ASSET}) from ${REPO}@latest..."
if [ -n "$TOKEN" ]; then
  API_URL="https://api.github.com/repos/${REPO}/releases/tags/latest"
  download_with_retry "$API_URL" "${TMPDIR}/release.json" 45 "application/vnd.github+json"
  SUM_API_URL="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(next((a["url"] for a in d.get("assets",[]) if a.get("name")=="SHA256SUMS.txt"), ""))' "${TMPDIR}/release.json")"
  BIN_API_URL="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); n=sys.argv[2]; print(next((a["url"] for a in d.get("assets",[]) if a.get("name")==n), ""))' "${TMPDIR}/release.json" "$ASSET")"
  if [ -z "$SUM_API_URL" ] || [ -z "$BIN_API_URL" ]; then
    echo "Missing SHA256SUMS.txt or ${ASSET} in private release ${REPO}@latest" >&2
    exit 1
  fi
  download_with_retry "$SUM_API_URL" "${TMPDIR}/SHA256SUMS.txt" 60 "application/octet-stream"
  download_with_retry "$BIN_API_URL" "${TMPDIR}/${ASSET}" 180 "application/octet-stream"
else
  download_with_retry "${BASE_URL}/SHA256SUMS.txt" "${TMPDIR}/SHA256SUMS.txt" 60 ""
  download_with_retry "${BASE_URL}/${ASSET}" "${TMPDIR}/${ASSET}" 180 ""
fi

echo "[2/6] Verifying SHA-256 checksum..."
(cd "$TMPDIR" && grep -E "[[:space:]]${ASSET}\$" SHA256SUMS.txt | sha256sum -c -)

if [ -n "$DOWNLOAD_ONLY_PATH" ]; then
  install -m 0755 "${TMPDIR}/${ASSET}" "$DOWNLOAD_ONLY_PATH"
  echo "Downloaded & verified ${ASSET} -> ${DOWNLOAD_ONLY_PATH}"
  exit 0
fi

if [ "$FORCE" != "--force" ] && [ -x "$BIN_PATH" ]; then
  NEW_SHA="$(sha256sum "${TMPDIR}/${ASSET}" | awk '{print $1}')"
  CUR_SHA="$(sha256sum "$BIN_PATH" | awk '{print $1}')"
  if [ "$NEW_SHA" = "$CUR_SHA" ]; then
    if wait_healthy 10 "$EXPECTED_COMMIT" 0; then
      echo "Already running exact latest release binary (${CUR_SHA}) & healthy: ${HEALTH_BODY}"
      if [ "$UPGRADE_FLEET" -eq 1 ]; then
        fleet_args=(--upgrade-fleet --stage rest --expected-commit "${EXPECTED_COMMIT}" --soak 5s)
        [ "$FLEET_STRICT" -eq 1 ] && fleet_args+=(--fleet-strict)
        "$BIN_PATH" "${fleet_args[@]}"
      fi
      exit 0
    fi
    echo "Binary SHA matches (${CUR_SHA}), but /healthz check (${HEALTH_FAIL_REASON:-failed}) triggered reinstall..."
  fi
fi

echo "[3/6] Snapshotting healthy N-1 fallback & installing update..."
if [ -f "$BIN_PATH" ]; then
  if CUR_HEALTH="$(curl -fsS --max-time 3 "http://127.0.0.1:${PORT}/healthz" 2>/dev/null)" && check_healthz_payload "$CUR_HEALTH" "" 0 >/dev/null 2>&1; then
    cp -f "$BIN_PATH" "$LAST_GOOD_PATH"
    chmod 0755 "$LAST_GOOD_PATH"
  fi
  cp -f "$BIN_PATH" "$BACKUP_PATH"
fi
systemctl stop "$SERVICE_NAME" || true
install -m 0755 "${TMPDIR}/${ASSET}" "$BIN_PATH"

echo "[4/6] Starting ${SERVICE_NAME}..."
systemctl start "$SERVICE_NAME"

echo "[5/6] Verifying local http://127.0.0.1:${PORT}/healthz (up to ${HEALTH_WAIT_SECONDS}s)..."
HEALTH_BODY=""
HEALTH_FAIL_REASON=""
if ! wait_healthy "$HEALTH_WAIT_SECONDS" "$EXPECTED_COMMIT" 0; then
  rollback_main "startup gate timeout: ${HEALTH_FAIL_REASON:-unhealthy}"
fi
echo "Initial readiness OK: ${HEALTH_BODY}"

echo "[6/6] Running ${SOAK_SECONDS}s anti-crash-loop soak verification..."
sleep "$SOAK_SECONDS"
if ! systemctl is-active --quiet "$SERVICE_NAME"; then
  rollback_main "service inactive during ${SOAK_SECONDS}s soak"
fi
if ! wait_healthy 6 "$EXPECTED_COMMIT" 6; then
  rollback_main "soak gate failed: ${HEALTH_FAIL_REASON:-crash-loop}"
fi

echo "SUCCESS! ${SERVICE_NAME} verified healthy after ${SOAK_SECONDS}s soak:"
echo "$HEALTH_BODY"

if [ "$UPGRADE_FLEET" -eq 1 ]; then
  echo "[fleet] Starting post-Main worker rollout..."
  fleet_args=(--upgrade-fleet --stage rest --expected-commit "${EXPECTED_COMMIT}" --soak 5s)
  [ "$FLEET_STRICT" -eq 1 ] && fleet_args+=(--fleet-strict)
  "$BIN_PATH" "${fleet_args[@]}"
fi
