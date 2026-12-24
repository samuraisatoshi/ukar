#!/usr/bin/env node
// scripts/hooks/a2a-subscribe.js — A2A idle-wake SSE subscriber (CD-756, CD-965).
//
// Node.js replacement for a2a-subscribe.sh — eliminates bash pipe subshell bug
// where DATA_RECEIVED was set inside a pipe subshell and never propagated to the
// outer loop, causing ATTEMPTS to always increment and the subscriber to exit after
// ~3min regardless of received messages.
//
// Holds an SSE connection to GET /tools/agent.receive for THIS agent and, on each
// pushed event, emits a desktop notification to wake a human-attended idle session.
// Message CONTENT is delivered durably by the PULL hook (a2a-receive.js) on the
// agent's next activity — this subscriber is a pure WAKE SIGNAL, never drains inbox.
//
// Reconnects infinitely with exponential backoff (1→2→4→8→30s cap).
// Re-announces into the roster before each connection attempt.
"use strict";
const http = require("node:http");
const { execFileSync } = require("node:child_process");
const a2aClient = require("./a2a-client.js"); // CD-A2A-ANNOUNCE-UDS-TRUST: announce over UDS

const UKAR_PORT = (() => {
  const addr = process.env.UKAR_ADDR || "";
  const m = addr.match(/:(\d+)$/);
  return m ? m[1] : "6583";
})();

// Identity: session_id as first arg (spawned by a2a-session.js), then env fallbacks.
const agent =
  process.argv[2] ||
  process.env.UKAR_A2A_SESSION ||
  process.env.UKAR_AGENT_NAME ||
  "";
if (!agent) process.exit(0);

// CD-A2A-DAEMON-LEAK: cwd + Claude Code PID passed by a2a-session.js so this
// detached daemon (1) announces a resolvable workspace instead of a cwd-less
// transient ghost, and (2) self-terminates when the session dies. Without this,
// orphan daemons re-create transient roster rows forever.
const cwd = process.argv[3] || "";
const ccPid = Number(process.argv[4]) || 0;
const START_MS = Date.now();
const MAX_LIFE_MS = 12 * 60 * 60 * 1000; // hard TTL backstop (crash / unreliable ppid)

// sessionAlive: the daemon is orphaned (ppid→1) immediately even for a live
// session, so ppid can't distinguish alive/dead. The Claude Code PID can:
// process.kill(pid, 0) throws ESRCH once that process is gone (clean stop OR crash).
// When ccPid is unknown (0), rely on a2a-stop's pkill + the hard TTL.
function sessionAlive() {
  if (Date.now() - START_MS > MAX_LIFE_MS) return false;
  if (!ccPid) return true;
  try {
    process.kill(ccPid, 0);
    return true;
  } catch {
    return false;
  }
}

// notify shows a desktop notice. The programs get an argv array (no shell), so
// the agent name and the message cannot inject a command. Windows has no
// notify program in the base system, so it only writes the bell line.
function notify(msg) {
  const title = `A2A: ${agent.slice(0, 16)}`;
  const text = String(msg);
  try {
    if (process.platform === "darwin") {
      // AppleScript string literals use the same escapes as JSON for " and \.
      execFileSync("osascript", ["-e", `display notification ${JSON.stringify(text)} with title ${JSON.stringify(title)}`], {
        stdio: "ignore",
        timeout: 2000,
      });
      return;
    }
    if (process.platform !== "win32") {
      execFileSync("notify-send", [title, text], { stdio: "ignore", timeout: 2000 });
      return;
    }
  } catch {
    /* no notify program — fall through to the bell line */
  }
  try {
    process.stderr.write(`\x07[${title}] ${text}\n`);
  } catch {
    /* non-fatal */
  }
}

function announce() {
  // CD-A2A-ANNOUNCE-UDS-TRUST: re-announce over the authenticated UDS (fallback
  // TCP) so the server's peercred anchor authorizes the identity rebind without a
  // secret — this daemon holds no cached credential of its own. postTool is
  // fail-open (returns null when ukar-core is offline; the caller just retries).
  a2aClient.postTool("agent.roster-announce", cwd ? { session_id: agent, cwd } : { session_id: agent });
}

let backoff = 1000;

function connect() {
  if (!sessionAlive()) process.exit(0); // CD-A2A-DAEMON-LEAK: session gone — don't re-announce a ghost
  announce();

  const req = http.get(
    `http://127.0.0.1:${UKAR_PORT}/tools/agent.receive?agent_id=${encodeURIComponent(agent)}`,
    { headers: { Accept: "text/event-stream" } },
    (res) => {
      backoff = 1000; // reset backoff on successful connection
      let buf = "";
      res.on("data", (chunk) => {
        buf += chunk.toString();
        const lines = buf.split("\n");
        buf = lines.pop(); // keep incomplete last line
        for (const line of lines) {
          if (line.startsWith("data:")) {
            notify("New A2A message. Make a tool call. The PULL hook then drains the content.");
          }
        }
      });
      res.on("end", scheduleReconnect);
      res.on("error", scheduleReconnect);
    },
  );

  req.on("error", scheduleReconnect);
  req.setTimeout(0); // SSE is long-lived — no socket timeout
}

function scheduleReconnect() {
  const delay = backoff;
  backoff = Math.min(backoff * 2, 30000);
  setTimeout(connect, delay);
}

connect();

// CD-1131: periodic heartbeat independent of tool activity. The SSE connection is
// long-lived, so without this an idle session would only re-announce on reconnect and
// eventually expire from the roster despite being alive. Re-announcing every 2 min
// keeps LastHeartbeat fresh so the session stays discoverable while idle.
const HEARTBEAT_MS = 120000;
setInterval(() => {
  // CD-A2A-DAEMON-LEAK: stop heartbeating (and exit) once the session is gone,
  // so the roster row expires instead of being kept alive forever as a transient ghost.
  if (!sessionAlive()) process.exit(0);
  announce();
}, HEARTBEAT_MS);
