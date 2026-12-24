#!/usr/bin/env bash
# Measures interrupt and delete of a RUNNING session on an isolated opencode v2 server. No model call:
# the provider is a local stand-in that never answers. Usage: scripts/probe-opencode-v2-abort.sh [dir]. CD-SWARM-WORKER-SESSION-WIRING.
set -u
# Always a fixed subdirectory, so a bad argument never removes a parent directory.
B="${1:-${TMPDIR:-/tmp}}/ukar-opencode-v2-abort-probe"
rm -rf "$B"; mkdir -p "$B"/{cfg/opencode,data,state,cache/opencode,proj}
cat > "$B/stub.py" <<'EOF'
import http.server, sys, time, socketserver
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        sys.stderr.write("POST %s\n" % self.path); sys.stderr.flush(); time.sleep(600)
    def log_message(self, *a): pass
class S(socketserver.ThreadingMixIn, http.server.HTTPServer): daemon_threads = True
S(('127.0.0.1', int(sys.argv[1])), H).serve_forever()
EOF
freep() { python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])'; }
HP=$(freep); PORT=$(freep)
# The throwaway password never goes on a command line (ps): curl reads it from a mode-600 config file.
CFG="$B/curl.cfg"; PW=$(head -c 24 /dev/urandom | base64 | tr -dc 'A-Za-z0-9')
( umask 077; printf 'user = "opencode:%s"\n' "$PW" > "$CFG" )
python3 -I "$B/stub.py" "$HP" 2> "$B/stub.log" & HPID=$!
jq -n --arg u "http://127.0.0.1:$HP/v1" '{provider:{stub:{npm:"@ai-sdk/openai-compatible",name:"stub",options:{baseURL:$u},models:{m:{name:"m"}}}}}' > "$B/cfg/opencode/opencode.json"
# The provider package only; no MCP entries, no auth file.
[ -d "$HOME/.config/opencode/node_modules" ] && ln -s "$HOME/.config/opencode/node_modules" "$B/cfg/opencode/node_modules"
cd "$B/proj" || exit 1
XDG_CONFIG_HOME="$B/cfg" XDG_DATA_HOME="$B/data" XDG_STATE_HOME="$B/state" XDG_CACHE_HOME="$B/cache" OPENCODE_SERVER_PASSWORD="$PW" \
  opencode serve --hostname 127.0.0.1 --port "$PORT" > "$B/serve.out" 2>&1 & OPID=$!
unset PW
cleanup() { rm -f "$CFG"; kill $OPID $HPID 2>/dev/null; sleep 1; kill -9 $OPID 2>/dev/null; }
trap cleanup EXIT
trap 'exit 1' INT TERM HUP PIPE
for _ in $(seq 1 60); do curl -s -o /dev/null -K "$CFG" "http://127.0.0.1:$PORT/api/session" && break; sleep 0.5; done
api() { curl -s -m 20 -K "$CFG" -X "$1" -w ' [HTTP %{http_code}]' ${3:+-H 'content-type: application/json' -d "$3"} "http://127.0.0.1:$PORT$2"; echo; }
get() { curl -s -K "$CFG" "http://127.0.0.1:$PORT$1"; }
run_case() { # $1 label, $2 interrupt|delete
  local SID
  SID=$(curl -s -K "$CFG" -H 'content-type: application/json' -d '{"title":"ukar:probe:'"$1"'","location":{"directory":"'"$B/proj"'"},"model":{"id":"m","providerID":"stub"}}' "http://127.0.0.1:$PORT/api/session" | jq -r .data.id)
  echo "== $1 ($2) session $SID"
  api POST "/api/session/$SID/prompt" '{"text":"hello"}' >/dev/null
  sleep 2; echo "active before: $(api GET /api/session/active)"
  if [ "$2" = interrupt ]; then echo "interrupt: $(api POST "/api/session/$SID/interrupt")"; echo "again: $(api POST "/api/session/$SID/interrupt")"
  else echo "delete: $(api DELETE "/api/session/$SID")"; fi
  sleep 1.5; echo "active after: $(api GET /api/session/active)"
  echo "session: $(get "/api/session/$SID" | jq -c '{outcome:.data.outcome,idle:.data.time.idle,tag:._tag}')"
  echo "newest message: $(get "/api/session/$SID/message?order=desc&limit=1" | jq -c '[.data[]?|{type,outcome,error}]')"
}
echo "opencode --version: $(opencode --version 2>&1 | head -1)"
run_case int interrupt
run_case del delete
echo "list ?search=ukar:probe: $(get "/api/session?search=ukar:probe" | jq -c '[.data[]|{id,title}]')"
echo "unknown interrupt: $(api POST /api/session/ses_unknown0000000000000000000/interrupt)"
echo "stand-in model requests: $(wc -l < "$B/stub.log" | tr -d ' ')"
