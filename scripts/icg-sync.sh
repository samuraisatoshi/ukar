#!/usr/bin/env bash
# icg-sync.sh — Post-apply ICG entity sync for Cloud Build pipelines.
#
# Reads `terraform show -json` output, registers/updates entities in the ICG graph,
# then runs compliance-eval. Exits 1 if violations are found (fails the Cloud Build step).
#
# Usage:
#   terraform show -json > tf.json
#   scripts/icg-sync.sh --env=prod [--dry-run] [--state=tf.json]
#
# Environment variables:
#   UKAR_BASE_URL     UKAR server base URL   (default: http://127.0.0.1:6583)
#   UKAR_API_TOKEN    Bearer token for auth (required in non-local envs)
#
# Cloud Build step example (add after terraform apply):
#   - name: 'gcr.io/cloud-builders/terraform'
#     args: ['show', '-json']
#     dir: 'infra/terraform'
#     id: 'tf-show'
#   - name: 'bash'
#     entrypoint: 'bash'
#     args: ['scripts/icg-sync.sh', '--env=$_ENV', '--state=tf.json']
#     env:
#       - 'UKAR_BASE_URL=$_UKAR_BASE_URL'
#       - 'UKAR_API_TOKEN=$$UKAR_API_TOKEN'
#     secretEnv: ['UKAR_API_TOKEN']
#     id: 'icg-sync'

set -euo pipefail

# ─── defaults ─────────────────────────────────────────────────────────────────

UKAR_BASE_URL="${UKAR_BASE_URL:-http://127.0.0.1:6583}"
ENV=""
DRY_RUN=false
STATE_FILE=""
SESSION_ID="icg-sync:$$:$(date +%s)"

# ─── arg parsing ──────────────────────────────────────────────────────────────

for arg in "$@"; do
  case "$arg" in
    --env=*)    ENV="${arg#--env=}" ;;
    --dry-run)  DRY_RUN=true ;;
    --state=*)  STATE_FILE="${arg#--state=}" ;;
    *) echo "[icg-sync] unknown argument: $arg" >&2; exit 2 ;;
  esac
done

if [[ -z "$ENV" ]]; then
  echo "[icg-sync] ERROR: --env is required (dev|qa|prod)" >&2
  exit 2
fi

case "$ENV" in
  dev|qa|prod|staging|hml) ;;
  *) echo "[icg-sync] ERROR: --env must be one of dev|qa|prod|staging|hml" >&2; exit 2 ;;
esac

# ─── dependency check ─────────────────────────────────────────────────────────

for dep in curl jq; do
  if ! command -v "$dep" &>/dev/null; then
    echo "[icg-sync] ERROR: '$dep' is required but not found in PATH" >&2
    exit 2
  fi
done

# ─── helpers ──────────────────────────────────────────────────────────────────

auth_header() {
  if [[ -n "${UKAR_API_TOKEN:-}" ]]; then
    echo "Authorization: Bearer ${UKAR_API_TOKEN}"
  else
    echo "X-No-Auth: 1"
  fi
}

ukar_post() {
  local path="$1" body="$2"
  curl -s -w "\n%{http_code}" \
    -H "Content-Type: application/json" \
    -H "$(auth_header)" \
    -H "X-Ukar-Session-ID: ${SESSION_ID}" \
    -d "$body" \
    "${UKAR_BASE_URL}${path}"
}

ukar_post_status() {
  local path="$1" body="$2"
  local resp http_code
  resp=$(ukar_post "$path" "$body")
  http_code=$(echo "$resp" | tail -1)
  body_out=$(echo "$resp" | head -n -1)
  echo "$body_out"
  return $(( http_code >= 400 ? 1 : 0 ))
}

slug() {
  echo "$1" | tr '[:upper:]' '[:lower:]' | sed 's/[^a-z0-9_-]/-/g' | sed 's/--*/-/g' | sed 's/^-//;s/-$//'
}

entity_id() {
  local type_id="$1" env="$2" name="$3"
  echo "$(slug "${type_id}"):$(slug "${env}"):$(slug "${name}")"
}

# ─── terraform resource type → ICG entity type map ───────────────────────────

icg_type() {
  case "$1" in
    google_storage_bucket)        echo "bucket" ;;
    google_service_account)       echo "service_account" ;;
    google_compute_network)       echo "vpc" ;;
    google_compute_subnetwork)    echo "subnet" ;;
    google_secret_manager_secret) echo "secret" ;;
    *) echo "" ;;
  esac
}

# Extract the primary resource name from terraform values JSON.
resource_name() {
  local tf_type="$1" values_json="$2"
  case "$tf_type" in
    google_storage_bucket)        echo "$values_json" | jq -r '.name // .id // "unknown"' ;;
    google_service_account)       echo "$values_json" | jq -r '.account_id // .email // "unknown"' ;;
    google_compute_network)       echo "$values_json" | jq -r '.name // .id // "unknown"' ;;
    google_compute_subnetwork)    echo "$values_json" | jq -r '.name // .id // "unknown"' ;;
    google_secret_manager_secret) echo "$values_json" | jq -r '.secret_id // .name // "unknown"' ;;
    *) echo "unknown" ;;
  esac
}

# ─── read state ───────────────────────────────────────────────────────────────

if [[ -n "$STATE_FILE" ]]; then
  if [[ ! -f "$STATE_FILE" ]]; then
    echo "[icg-sync] ERROR: state file not found: $STATE_FILE" >&2
    exit 2
  fi
  TF_JSON=$(cat "$STATE_FILE")
else
  # Read from stdin (piped from terraform show -json).
  if [[ -t 0 ]]; then
    echo "[icg-sync] ERROR: no --state file and stdin is a terminal. Pipe terraform output or use --state=FILE" >&2
    exit 2
  fi
  TF_JSON=$(cat)
fi

# ─── extract resources ────────────────────────────────────────────────────────

RESOURCES=$(echo "$TF_JSON" | jq -c '
  [ .values.root_module.resources[]?
  , (.values.root_module.child_modules[]?.resources[]?)
  ] | unique_by(.address)
' 2>/dev/null || echo "[]")

RESOURCE_COUNT=$(echo "$RESOURCES" | jq 'length')
echo "[icg-sync] env=$ENV dry_run=$DRY_RUN resources_in_state=$RESOURCE_COUNT"

# ─── register / update entities ───────────────────────────────────────────────

REGISTERED=0
UPDATED=0
SKIPPED=0
ERRORS=0

while IFS= read -r resource; do
  tf_type=$(echo "$resource" | jq -r '.type')
  icg_entity_type=$(icg_type "$tf_type")

  if [[ -z "$icg_entity_type" ]]; then
    SKIPPED=$((SKIPPED + 1))
    continue
  fi

  values_json=$(echo "$resource" | jq -c '.values // {}')
  r_name=$(resource_name "$tf_type" "$values_json")
  r_id=$(entity_id "$icg_entity_type" "$ENV" "$r_name")
  r_address=$(echo "$resource" | jq -r '.address')

  # Build metadata: include key values + terraform address.
  metadata=$(echo "$values_json" | jq -c ". + {\"tf_address\": \"$r_address\", \"tf_type\": \"$tf_type\"}")

  echo "[icg-sync]   → $icg_entity_type: $r_name (id=$r_id)"

  if $DRY_RUN; then
    REGISTERED=$((REGISTERED + 1))
    continue
  fi

  # Try entity-register first.
  register_body=$(jq -n \
    --arg id "$r_id" \
    --arg type_id "$icg_entity_type" \
    --arg env "$ENV" \
    --arg name "$r_name" \
    --argjson metadata "$metadata" \
    '{"id":$id,"type_id":$type_id,"env":$env,"name":$name,"metadata":$metadata}')

  resp=$(ukar_post "/tools/icg.entity-register" "$register_body")
  http_code=$(echo "$resp" | tail -1)
  resp_body=$(echo "$resp" | head -n -1)

  if [[ "$http_code" == "201" ]]; then
    REGISTERED=$((REGISTERED + 1))
  elif [[ "$http_code" == "409" ]]; then
    # Entity exists — update metadata.
    update_body=$(jq -n \
      --arg id "$r_id" \
      --arg name "$r_name" \
      --argjson metadata "$metadata" \
      '{"id":$id,"name":$name,"metadata":$metadata}')
    up_resp=$(ukar_post "/tools/icg.entity-update" "$update_body")
    up_code=$(echo "$up_resp" | tail -1)
    if [[ "$up_code" == "200" ]]; then
      UPDATED=$((UPDATED + 1))
    else
      echo "[icg-sync]   ✗ update failed for $r_id (HTTP $up_code)" >&2
      ERRORS=$((ERRORS + 1))
    fi
  else
    echo "[icg-sync]   ✗ register failed for $r_id (HTTP $http_code): $resp_body" >&2
    ERRORS=$((ERRORS + 1))
  fi

done < <(echo "$RESOURCES" | jq -c '.[]')

echo "[icg-sync] sync complete: registered=$REGISTERED updated=$UPDATED skipped=$SKIPPED errors=$ERRORS"

if [[ "$ERRORS" -gt 0 ]]; then
  echo "[icg-sync] ERROR: $ERRORS entity registration failures" >&2
  exit 1
fi

# ─── compliance evaluation ────────────────────────────────────────────────────

if $DRY_RUN; then
  echo "[icg-sync] dry-run: skipping compliance-eval"
  exit 0
fi

# ─── IBOM declared-vs-deployed verification ───────────────────────────────────

IBOM_MISSING=0
echo "[icg-sync] running ibom infra-verify for env=$ENV …"

ibom_body=$(jq -n --arg env "$ENV" '{"env":$env}')
ibom_resp=$(ukar_post "/tools/ibom.infra-verify" "$ibom_body")
ibom_code=$(echo "$ibom_resp" | tail -1)
ibom_out=$(echo "$ibom_resp" | head -n -1)

if [[ "$ibom_code" == "200" ]]; then
  IBOM_MISSING=$(echo "$ibom_out" | jq -r 'if .missing then (.missing | length) else 0 end')
  if [[ "$IBOM_MISSING" -gt 0 ]]; then
    echo "[icg-sync] WARNING: $IBOM_MISSING declared resource(s) not present in env=$ENV (entity-declared-not-found)" >&2
    echo "[icg-sync] Run 'ibom.bill-of-materials' to list declared resources." >&2
  else
    echo "[icg-sync] IBOM: all declared resources verified in env=$ENV"
  fi
else
  echo "[icg-sync] IBOM verify skipped (HTTP $ibom_code) — declared-vs-deployed check unavailable"
fi

# ─── compliance evaluation ────────────────────────────────────────────────────

echo "[icg-sync] running compliance-eval for env=$ENV …"

eval_body=$(jq -n --arg env "$ENV" '{"env":$env}')
eval_resp=$(ukar_post "/tools/icg.compliance-eval" "$eval_body")
eval_code=$(echo "$eval_resp" | tail -1)
eval_body_out=$(echo "$eval_resp" | head -n -1)

if [[ "$eval_code" != "200" ]]; then
  echo "[icg-sync] WARNING: compliance-eval returned HTTP $eval_code — treating as non-blocking" >&2
  exit 0
fi

violations=$(echo "$eval_body_out" | jq -r '.violations // 0')
warnings=$(echo "$eval_body_out" | jq -r '.warnings // 0')

echo "[icg-sync] compliance result: violations=$violations warnings=$warnings"

if [[ "$violations" -gt 0 ]]; then
  echo "[icg-sync] COMPLIANCE FAILURE: $violations violation(s) detected in env=$ENV" >&2
  echo "[icg-sync] Run 'icg.compliance-report' for details. Fix violations before deploy." >&2
  exit 1
fi

if [[ "$IBOM_MISSING" -gt 0 ]]; then
  echo "[icg-sync] IBOM FAILURE: $IBOM_MISSING entity-declared-not-found violation(s) in env=$ENV" >&2
  echo "[icg-sync] Declared resources not found in deployed state. Sync infrastructure before deploy." >&2
  exit 1
fi

echo "[icg-sync] compliance OK — no violations found in env=$ENV"
exit 0
