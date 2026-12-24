#!/usr/bin/env bash
# Measures prompt semantics on an isolated opencode v2 server: one short prompt to a local model, nothing else.
# Usage: scripts/probe-opencode-v2-prompt.sh [out-file]  Env: PROBE_DIR, PROBE_PORT, PROBE_MODEL. CD-SWARM-OPENCODE-V2-API T01B.
set -u
B=${PROBE_DIR:-/tmp/ukar-opencode-v2-prompt-probe}; PORT=${PROBE_PORT:-4996}; OUT=${1:-$B/result.txt}
MODEL=${PROBE_MODEL:-ollama/llama3.2:latest}; PROVIDER=${MODEL%%/*}; MID=${MODEL#*/}
lsof -nP -iTCP:"$PORT" -sTCP:LISTEN -t >/dev/null 2>&1 && { echo "port $PORT busy"; exit 1; }
rm -rf "$B"; mkdir -p "$B/cfg" "$B/data" "$B/state" "$B/cache" "$B/proj" "$(dirname "$OUT")"
: > "$OUT"
log() { echo "$*" >> "$OUT"; }
now() { perl -MTime::HiRes=time -e 'printf "%.3f", time'; }
log "opencode --version: $(opencode --version 2>&1 | head -1); model: $MODEL"
SRC_CFG="$HOME/.config/opencode"; mkdir -p "$B/cfg/opencode"
if [ "${PROBE_COPY_PROVIDER:-0}" = 1 ] && jq -e --arg p "$PROVIDER" '.provider[$p]' "$SRC_CFG/opencode.json" >/dev/null 2>&1; then
  jq -c --arg p "$PROVIDER" '{provider: {($p): .provider[$p]}}' "$SRC_CFG/opencode.json" > "$B/cfg/opencode/opencode.json"
  [ -d "$SRC_CFG/node_modules" ] && ln -s "$SRC_CFG/node_modules" "$B/cfg/opencode/node_modules"
  for f in package.json bun.lock; do [ -f "$SRC_CFG/$f" ] && cp "$SRC_CFG/$f" "$B/cfg/opencode/$f"; done
  log "[config] only the $PROVIDER provider block of opencode.json is copied (no MCP entries); block keys: $(jq -c --arg p "$PROVIDER" '.provider[$p] | keys' "$B/cfg/opencode/opencode.json")"
fi
mkdir -p "$B/cache/opencode"
if [ -f "$HOME/.cache/opencode/models.json" ]; then # public model catalog, no credentials
  cp "$HOME/.cache/opencode/models.json" "$B/cache/opencode/models.json"; log "[cache] public model catalog copied"
fi
cd "$B/proj" || exit 1
env XDG_CONFIG_HOME="$B/cfg" XDG_DATA_HOME="$B/data" XDG_STATE_HOME="$B/state" XDG_CACHE_HOME="$B/cache" \
  perl -MPOSIX -e 'POSIX::setsid(); exec @ARGV' opencode serve --hostname 127.0.0.1 --port "$PORT" > "$B/serve.out" 2>&1 < /dev/null &
SRV=""
for _ in $(seq 1 25); do SRV=$(lsof -nP -iTCP:"$PORT" -sTCP:LISTEN -t | head -1); [ -n "$SRV" ] && break; sleep 1; done
PW=$(grep -o 'password [A-Za-z0-9_-]*' "$B/serve.out" | tail -1 | cut -d' ' -f2)
stop() {
  [ -n "$SRV" ] && kill "$SRV" 2>/dev/null; sleep 3; [ -n "$SRV" ] && kill -0 "$SRV" 2>/dev/null && kill -9 "$SRV" 2>/dev/null
  curl -s -m 10 http://127.0.0.1:11434/api/generate -d "{\"model\":\"$MID\",\"keep_alive\":0}" >/dev/null 2>&1
  log "stopped: $(lsof -nP -iTCP:"$PORT" -sTCP:LISTEN -t | wc -l | tr -d ' ') listeners left"; echo PROBE-DONE
}
trap stop EXIT
[ -n "$SRV" ] && [ -n "$PW" ] || { log "server did not start"; exit 1; }
api() { # method path [body]; body goes to $B/api.body; prints "code time"
  local m=$1 p=$2 b=${3:-}; local a=(-s -m 180 -u "opencode:$PW" -X "$m" -o "$B/api.body" -w '%{http_code} %{time_total}s')
  [ -n "$b" ] && a+=(-H 'content-type: application/json' -d "$b")
  curl "${a[@]}" "http://127.0.0.1:$PORT$p"
}
CREATE='{"location":{"directory":"'"$B/proj"'"},"model":{"id":"'"$MID"'","providerID":"'"$PROVIDER"'"},"permissions":[{"action":"*","resource":"*","effect":"allow"}]}'
log "[create] $(api POST /api/session "$CREATE")"
SID=$(jq -r '.data.id // empty' "$B/api.body"); [ -n "$SID" ] || { log "no session id"; exit 1; }
P0=$(now)
log "[prompt] POST /api/session/<id>/prompt {text} -> $(api POST "/api/session/$SID/prompt" '{"text":"Reply with the single word: ok"}') | body=$(head -c 200 "$B/api.body" | tr '\n\r' '  ')"
P1=$(now); log "[prompt] call returned $(perl -e "printf '%.3f', $P1-$P0") s after it was sent"
( curl -s -m 180 -u "opencode:$PW" -X POST -o /dev/null -w '%{http_code}' "http://127.0.0.1:$PORT/api/experimental/session/$SID/wait" > "$B/wait.code"; now > "$B/wait.end" ) &
WPID=$!
SEEN=0; GONE=0
for i in $(seq 1 360); do
  api GET /api/session/active >/dev/null; T=$(perl -e "printf '%.2f', $(now)-$P0")
  if jq -e --arg s "$SID" '.data[$s]' "$B/api.body" >/dev/null 2>&1; then
    [ "$SEEN" = 0 ] && log "[active] t=${T}s session present, value=$(jq -c --arg s "$SID" '.data[$s]' "$B/api.body")"; SEEN=1; GONE=0
  else
    [ "$SEEN" = 0 ] && [ "$i" = 1 ] && log "[active] t=${T}s session absent at first sample"
    GONE=$((GONE+1)); if [ "$GONE" = 1 ] && [ "$SEEN" = 1 ]; then log "[active] t=${T}s session absent after it was present"; fi
    [ "$GONE" -ge 3 ] && break
  fi
  sleep 0.5
done
wait "$WPID"; log "[wait] POST /api/experimental/session/<id>/wait -> $(cat "$B/wait.code") ended $(perl -e "printf '%.3f', $(cat "$B/wait.end")-$P1") s after the prompt call returned"
log "[session] $(api GET "/api/session/$SID") | $(jq -c '.data | {outcome, time, tokens, cost}' "$B/api.body")"
log "[messages] $(api GET "/api/session/$SID/message") | types=$(jq -c '[.data[] | .type]' "$B/api.body")"
log "[messages] last text: $(jq -r '[.. | .text? // empty | select(type=="string")] | .[-1] // "none"' "$B/api.body" | head -c 160)"
log "[messages] first message keys: $(jq -c '.data[0] | keys' "$B/api.body")"
api GET "/api/session/$SID/message" >/dev/null
log "[messages] idle message: $(jq -c '[.data[] | select(.type=="idle")] | .[0] | {outcome, error}' "$B/api.body" | head -c 400)"
log "[messages] assistant messages: $(jq -c '[.data[] | select(.type=="assistant")] | length' "$B/api.body")"
log "[delete] $(api DELETE "/api/session/$SID")"
