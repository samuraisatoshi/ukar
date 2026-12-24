#!/usr/bin/env bash
# Probes the opencode v2 HTTP contract on an isolated server. No model call: the prompt goes out with a bad body only.
# Usage: scripts/probe-opencode-v2-contract.sh [out-file]   Env: PROBE_DIR, PROBE_PORT. CD-SWARM-OPENCODE-V2-API T01.
set -u
B=${PROBE_DIR:-/tmp/ukar-opencode-v2-probe}; PORT=${PROBE_PORT:-4997}; OUT=${1:-$B/result.txt}
lsof -nP -iTCP:"$PORT" -sTCP:LISTEN -t >/dev/null 2>&1 && { echo "port $PORT busy"; exit 1; }
rm -rf "$B"; mkdir -p "$B/cfg" "$B/data" "$B/state" "$B/cache" "$B/proj" "$(dirname "$OUT")"
: > "$OUT"
echo "opencode --version: $(opencode --version 2>&1 | head -1)" >> "$OUT"
cd "$B/proj" || exit 1
env XDG_CONFIG_HOME="$B/cfg" XDG_DATA_HOME="$B/data" XDG_STATE_HOME="$B/state" XDG_CACHE_HOME="$B/cache" \
  perl -MPOSIX -e 'POSIX::setsid(); exec @ARGV' opencode serve --hostname 127.0.0.1 --port "$PORT" > "$B/serve.out" 2>&1 < /dev/null &
SRV=""
for _ in $(seq 1 25); do SRV=$(lsof -nP -iTCP:"$PORT" -sTCP:LISTEN -t | head -1); [ -n "$SRV" ] && break; sleep 1; done
PW=$(grep -o 'password [A-Za-z0-9_-]*' "$B/serve.out" | tail -1 | cut -d' ' -f2)
echo "server listening: $([ -n "$SRV" ] && echo yes || echo no); password found: $([ -n "$PW" ] && echo yes || echo no)" >> "$OUT"
echo "serve banner: $(sed -e 's/password [A-Za-z0-9_-]*/password [MASKED]/' "$B/serve.out" | head -3 | tr '\n' ' ')" >> "$OUT"
LAST=""
probe() { # label method path [body]; sets LAST to the response body file
  local l=$1 m=$2 p=$3 b=${4:-} meta
  LAST="$B/body.$l.tmp"
  if [ -n "$b" ]; then
    meta=$(curl -s -m 10 -u "opencode:$PW" -X "$m" -H 'content-type: application/json' -d "$b" -o "$LAST" -w '%{http_code} %{content_type}' "http://127.0.0.1:$PORT$p")
  else
    meta=$(curl -s -m 10 -u "opencode:$PW" -X "$m" -o "$LAST" -w '%{http_code} %{content_type}' "http://127.0.0.1:$PORT$p")
  fi
  local shape; shape=$(jq -c 'if type=="object" then {keys: keys} else type end' "$LAST" 2>/dev/null || echo "not-json")
  echo "[$l] $m $p -> $meta | shape=$shape | body=$(head -c 160 "$LAST" | tr '\n\r' '  ')" >> "$OUT"
}
DIR="$B/proj"
CREATE='{"location":{"directory":"'"$DIR"'"},"model":{"id":"llama3.2:latest","providerID":"ollama"},"permissions":[{"action":"*","resource":"*","effect":"allow"}]}'
CREATE_NOMODEL='{"location":{"directory":"'"$DIR"'"},"permissions":[{"action":"*","resource":"*","effect":"allow"}]}'
probe ready GET /api/session
probe ready-old GET /session
probe status-list GET /api/session/status
for p in /api/doc /api/openapi.json /openapi.json /doc /api/version /api/health /health /version /api/meta; do probe "disc$(echo "$p" | tr '/.' '__')" GET "$p"; done
OAS="$B/body.disc_openapi_json.tmp"
if jq -e .openapi "$OAS" >/dev/null 2>&1; then
  echo "[openapi] info=$(jq -c .info "$OAS")" >> "$OUT"
  echo "[openapi] SessionActive=$(jq -c '.components.schemas.SessionActive' "$OAS" | head -c 700)" >> "$OUT"
  for op in "/api/session/{sessionID}/prompt post" "/api/session/active get" "/api/experimental/session/{sessionID}/wait post" "/api/session/{sessionID} delete"; do
    echo "[openapi] ${op% *} ${op#* }: $(jq -c --arg p "${op% *}" --arg m "${op#* }" '.paths[$p][$m] | {description, codes: (.responses|keys)}' "$OAS")" >> "$OUT"
  done
fi
probe create POST /api/session "$CREATE"
SID=$(jq -r '.data.id // empty' "$LAST" 2>/dev/null)
if [ -z "$SID" ]; then probe create-nomodel POST /api/session "$CREATE_NOMODEL"; SID=$(jq -r '.data.id // empty' "$LAST" 2>/dev/null); fi
probe create-empty POST /api/session '{}'
echo "session id captured: $([ -n "$SID" ] && echo yes || echo no)" >> "$OUT"
if [ -n "$SID" ]; then
  probe get GET "/api/session/$SID"
  probe get-status GET "/api/session/$SID/status"
  probe active GET /api/session/active
  probe wait-idle POST "/api/experimental/session/$SID/wait"
  probe wait-unknown POST "/api/experimental/session/ses_doesnotexist0000/wait"
  probe get-messages GET "/api/session/$SID/message"
  probe get-messages2 GET "/api/session/$SID/messages"
  probe prompt-bad POST "/api/session/$SID/prompt" '{}'
  probe prompt-unknown POST "/api/session/ses_doesnotexist0000/prompt" '{"text":"x"}'
  probe list-after-create GET /api/session
  probe delete DELETE "/api/session/$SID"
  probe delete-again DELETE "/api/session/$SID"
  probe get-after-delete GET "/api/session/$SID"
fi
[ -n "$SRV" ] && kill "$SRV" 2>/dev/null; sleep 3; [ -n "$SRV" ] && kill -0 "$SRV" 2>/dev/null && kill -9 "$SRV" 2>/dev/null
echo "stopped: $(lsof -nP -iTCP:"$PORT" -sTCP:LISTEN -t | wc -l | tr -d ' ') listeners left" >> "$OUT"
echo PROBE-DONE
