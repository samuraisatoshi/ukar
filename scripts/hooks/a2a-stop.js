#!/usr/bin/env node
// scripts/hooks/a2a-stop.js — A2A SessionEnd hook (CD-763, EP-061; CD-A2A-STOP-SESSIONEND).
// Deregisters THIS session from the roster + reaps its subscribe daemon when the
// SESSION ends. MUST be wired to SessionEnd, NOT Stop: Claude Code's Stop hook fires
// at every turn-end, so running this on Stop deregistered idle agents each turn and
// killed their re-announce daemon, flapping them offline. Identity = session_id from
// stdin (no env var). TTL expiry (CD-760) is the fallback for sessions that vanish
// without a clean SessionEnd (kill -9). Fail-open: never blocks shutdown.
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const a2aClient = require("./a2a-client.js");
const proc = require("./a2a-proc.js"); // CD-A2A-WINDOWS-TRANSPORT: no pkill on win32

let sessionID = "";
try {
  const j = JSON.parse(fs.readFileSync(0, "utf8"));
  if (j && typeof j.session_id === "string") sessionID = j.session_id;
} catch {
  /* no/invalid stdin */
}
if (!sessionID) process.exit(0);

// Deregister through the shared client: no shell, so it works on Windows. A
// null answer means ukar-core is offline; TTL expiry then cleans up.
a2aClient.postTool("agent.roster-deregister", { session_id: sessionID }, { forceTCP: true, maxTime: 3 });

// CD-A2A-DAEMON-LEAK: end THIS session's detached a2a-subscribe.js daemon so it
// doesn't survive as an orphan that keeps re-announcing a cwd-less transient ghost
// into the roster. Scoped by sessionID (a UUID → no collateral kills). The daemon
// also self-terminates via the ccPid liveness check, but this is the immediate path.
// a2a-proc uses the session PID file (all platforms), then pkill on POSIX only.
proc.stopSubscriber(sessionID);

// CD-922: remove per-session file written by a2a-session.js (CD-912).
// Uses PPID (= Claude Code PID) as the filename key, matching what a2a-session.js writes.
try {
  const ppid = String(process.ppid || process.env.PPID || "");
  if (ppid) {
    const sessionFile = path.join(os.homedir(), ".config", "ukar", "sessions", ppid);
    fs.rmSync(sessionFile, { force: true });
  }
} catch {
  /* non-fatal */
}

// CD-1163: remove the by-CC coordination file (keyed by CLAUDE_CODE_SESSION_ID) on clean stop.
try {
  const ccid = process.env.CLAUDE_CODE_SESSION_ID;
  if (ccid) fs.rmSync(path.join(os.homedir(), ".config", "ukar", "sessions-by-cc", ccid), { force: true });
} catch {
  /* non-fatal */
}

// CD-997 (EP-097): sweep session files older than 24 h (stale from crashes / unclean stops).
try {
  const sessionsDir = path.join(os.homedir(), ".config", "ukar", "sessions");
  const cutoffMs = 24 * 60 * 60 * 1000;
  const now = Date.now();
  const entries = fs.readdirSync(sessionsDir, { withFileTypes: true });
  for (const entry of entries) {
    if (!entry.isFile()) continue;
    const fp = path.join(sessionsDir, entry.name);
    try {
      const stat = fs.statSync(fp);
      if (now - stat.mtimeMs > cutoffMs) fs.rmSync(fp, { force: true });
    } catch { /* skip */ }
  }
} catch { /* dir absent or unreadable */ }
process.exit(0);
