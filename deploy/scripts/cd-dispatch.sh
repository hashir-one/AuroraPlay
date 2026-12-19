#!/usr/bin/env bash
set -euo pipefail

# Restricted CD dispatcher invoked by aurora-runner (via sudo) or a command-locked SSH key.
# Accepts ONLY validated deploy-stage1, deploy-main, deploy-rest, rollback-main, or notify calls.

UPDATE_MAIN_BIN="${UPDATE_MAIN_BIN:-/usr/local/bin/aurora-update-main}"
TG_BIN="${TG_BIN:-/usr/local/bin/tg-dirl}"
HOOKS_ENV="${HOOKS_ENV:-/etc/tg-dirl/cd-hooks.env}"

if [ "$#" -eq 0 ] && [ -n "${SSH_ORIGINAL_COMMAND:-}" ]; then
  # Disallow shell metacharacters before word splitting SSH_ORIGINAL_COMMAND.
  if [[ "$SSH_ORIGINAL_COMMAND" =~ [\;\&\|\`\$\(\)\<\>\\] ]]; then
    echo "Forbidden characters in SSH command" >&2
    exit 1
  fi
  # shellcheck disable=SC2206
  set -- $SSH_ORIGINAL_COMMAND
  if [ "${1:-}" = "aurora-cd-dispatch" ] || [ "${1:-}" = "/usr/local/bin/aurora-cd-dispatch" ]; then
    shift
  fi
fi

ACTION="${1:-}"
if [ -z "$ACTION" ]; then
  echo "Usage: aurora-cd-dispatch <deploy-stage1|deploy-main|deploy-rest|rollback-main|notify> [options]" >&2
  exit 2
fi
shift || true

COMMIT=""
CANARY_COUNT="1"
SOAK_SEC="10"
FORCE_FLAG=""
STRICT_FLAG=""
NOTIFY_TITLE="AuroraPlay CD Update"
NOTIFY_BODY=""

validate_sha() {
  local sha="$1"
  if [[ ! "$sha" =~ ^[0-9a-fA-F]{7,40}$ ]]; then
    echo "Invalid commit SHA: $sha" >&2
    exit 2
  fi
}

parse_common_flags() {
  while [ "$#" -gt 0 ]; do
    case "$1" in
      --commit)
        COMMIT="${2:-}"
        validate_sha "$COMMIT"
        shift 2
        ;;
      --canary-count)
        CANARY_COUNT="${2:-}"
        if [[ ! "$CANARY_COUNT" =~ ^[12]$ ]]; then
          echo "Invalid --canary-count (allowed: 1 or 2): $CANARY_COUNT" >&2
          exit 2
        fi
        shift 2
        ;;
      --soak)
        SOAK_SEC="${2:-}"
        if [[ ! "$SOAK_SEC" =~ ^[0-9]{1,3}$ ]]; then
          echo "Invalid --soak seconds: $SOAK_SEC" >&2
          exit 2
        fi
        shift 2
        ;;
      --force)
        FORCE_FLAG="--force"
        shift
        ;;
      --fleet-strict)
        STRICT_FLAG="--fleet-strict"
        shift
        ;;
      --title)
        NOTIFY_TITLE="${2:-AuroraPlay CD Update}"
        shift 2
        ;;
      --body)
        NOTIFY_BODY="${2:-}"
        shift 2
        ;;
      *)
        echo "Disallowed option for aurora-cd-dispatch: $1" >&2
        exit 2
        ;;
    esac
  done
}

parse_common_flags "$@"

if [ "$ACTION" != "notify" ] && [ -z "${AURORA_LOCK_HELD:-}" ] && command -v flock >/dev/null 2>&1; then
  exec 9>/run/aurora-update.lock
  if ! flock -w 120 9; then
    echo "Timed out waiting for /run/aurora-update.lock (another update in progress)" >&2
    exit 1
  fi
  export AURORA_LOCK_HELD=1
fi

trigger_standby_webhooks() {
  if [ ! -f "$HOOKS_ENV" ]; then
    return 0
  fi
  local raw_urls
  raw_urls="$(grep -E '^KOYEB_DEPLOY_WEBHOOK_URLS=' "$HOOKS_ENV" | tail -n 1 | cut -d= -f2- | tr -d '"' | tr -d "'" || true)"
  if [ -z "$raw_urls" ]; then
    return 0
  fi
  echo "[cd-standby] Triggering Tier-3 standby container deploy hooks..."
  IFS=',' read -ra HOOKS <<< "$raw_urls"
  local idx=0
  for hook in "${HOOKS[@]}"; do
    hook="$(echo "$hook" | tr -d '[:space:]')"
    [ -z "$hook" ] && continue
    idx=$((idx + 1))
    if curl -fsS -X POST --max-time 15 "$hook" >/dev/null 2>&1; then
      echo "[cd-standby] Triggered standby hook #${idx} successfully."
    else
      echo "[cd-standby] Warning: standby hook #${idx} returned non-2xx (Main & VPS fleet remain unaffected)." >&2
    fi
  done
}

case "$ACTION" in
  deploy-stage1)
    [ -n "$COMMIT" ] || { echo "--commit is required for deploy-stage1" >&2; exit 2; }
    STAGE_TMP="$(mktemp -d /tmp/aurora-cd-stage1.XXXXXX)"
    trap 'rm -rf "$STAGE_TMP"' EXIT
    STAGE_BIN="${STAGE_TMP}/tg-dirl"
    "$UPDATE_MAIN_BIN" --download-only "$STAGE_BIN"
    args=(--upgrade-fleet --stage canary --canary-count "$CANARY_COUNT" --expected-commit "$COMMIT" --soak "${SOAK_SEC}s")
    [ -n "$STRICT_FLAG" ] && args+=(--fleet-strict)
    exec "$STAGE_BIN" "${args[@]}"
    ;;
  deploy-main)
    [ -n "$COMMIT" ] || { echo "--commit is required for deploy-main" >&2; exit 2; }
    args=(--commit "$COMMIT")
    [ -n "$FORCE_FLAG" ] && args+=(--force)
    exec "$UPDATE_MAIN_BIN" "${args[@]}"
    ;;
  deploy-rest)
    [ -n "$COMMIT" ] || { echo "--commit is required for deploy-rest" >&2; exit 2; }
    args=(--upgrade-fleet --stage rest --canary-count "$CANARY_COUNT" --expected-commit "$COMMIT" --soak "5s")
    [ -n "$STRICT_FLAG" ] && args+=(--fleet-strict)
    "$TG_BIN" "${args[@]}"
    trigger_standby_webhooks
    ;;
  rollback-main)
    exec "$UPDATE_MAIN_BIN" --rollback
    ;;
  notify)
    exec "$TG_BIN" --cd-notify --cd-title "$NOTIFY_TITLE" --cd-body "$NOTIFY_BODY"
    ;;
  *)
    echo "Unknown subcommand: $ACTION" >&2
    exit 2
    ;;
esac
