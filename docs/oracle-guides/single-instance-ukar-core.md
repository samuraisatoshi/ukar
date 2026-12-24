title: single instance ukar-core guide
namespace: oracle
tags: [ukar-core, single-instance, roster-split, port-6583, start-ukar-sh]
domain: patterns
search_phrases:
  - single instance ukar-core roster split port 6583 kill-before-start start-ukar
  - ukar-core single instance roster split diagnosis lsof agent not found
  - ukar-core single instance errors port busy roster split kill before start

## single-instance-ukar-core

Two `ukar-core` processes on the same port keep separate in-memory A2A rosters. Each process sees only its own registered agents, so cross-process calls fail (`CD-942`).

The binary runs a standard `http.Server` with `ListenAndServe` on `deps.addr` in `cmd/ukar-core/main.go`. Script `start-ukar.sh` sets `UKAR_ADDR` to `127.0.0.1:6583` by default and extracts `UKAR_PORT` via `${UKAR_ADDR##*:}`.

Symptom: MCP tools and HTTP `curl` see different A2A roster states. An agent appears in `agent_roster` on one side but stays unreachable on the other.

Rule: keep one `ukar-core` instance alive per port. Stop any existing process before you start a new one.

## single-instance-kill-before-start

`start-ukar.sh` runs kill-before-start before it launches the binary:

1. It collects PIDs on the port with `_EXISTING_PIDS=$(lsof -ti :"$UKAR_PORT" 2>/dev/null || true)`.
2. If PIDs exist, it runs `echo "$_EXISTING_PIDS" | xargs kill` and `sleep 0.3`.
3. It sends standard `SIGTERM` (not `kill -9`), so the old process shuts down cleanly.
4. It launches the new process with `exec "$BINARY"`, or `nohup "$BINARY" > /tmp/ukar-core.log 2>&1 &` with `--daemon`.

Every restart through `start-ukar.sh` triggers this sequence, including automatic post-commit hook restarts.

## diagnose-single-instance-ukar-core

Run `lsof -i :6583` to diagnose a roster split. A healthy instance shows one `LISTEN` line. Two lines indicate two `ukar-core` processes competing for the port with separate rosters.

You can also compare MCP `agent_roster` against `curl -X POST http://127.0.0.1:6583/tools/agent.roster`. Different sessions prove that sender and receiver use separate rosters.

In `--daemon` mode, `start-ukar.sh` loops on `lsof -ti :"$UKAR_PORT"` and prints `ukar-core ready on :$UKAR_PORT`. If you see two `LISTEN` lines, restart via `start-ukar.sh` to consolidate to one instance.

## errors-single-instance-ukar-core

- Roster split: an agent shows online in `agent_roster`, but A2A calls fail because they hit another process. Restart via `start-ukar.sh` to stop old PIDs first.
- Bind error `port already in use`: another process holds port `6583`. `start-ukar.sh` clears it with `lsof -ti :"$UKAR_PORT" | xargs kill` and `sleep 0.3` before `exec`.
- Residual process blocking start: run `start-ukar.sh` to free the port with kill-before-start.
- Dev checkout note: a stale build is not the cause here. `start-ukar.sh` rebuilds with `go build -mod=mod` and refuses to run a stale binary. Roster failures point to duplicate instances, not an outdated binary.
