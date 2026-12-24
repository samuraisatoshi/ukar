#!/usr/bin/env node
// scripts/hooks/a2a-session.js — A2A SessionStart hook (CD-763, EP-061).
// Identity without env var: the Claude Code session_id (from stdin) IS the A2A
// identity. This hook (1) announces the session into the roster (CD-760) with cwd
// + git branch, (2) launches the idle-wake SSE subscriber (CD-756) detached,
// passing the session_id, and (3) injects the session_id + usage hints as
// additionalContext so the agent can self-name (agent.iam) and be addressed.
// Fail-open: any error is swallowed so session start is never blocked.
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const a2aClient = require("./a2a-client.js"); // CD-1279: identity credential bootstrap
const proc = require("./a2a-proc.js"); // CD-A2A-WINDOWS-TRANSPORT: no sleep/pgrep

let sessionID = "";
let cwd = process.cwd();
try {
  const j = JSON.parse(fs.readFileSync(0, "utf8"));
  if (j && typeof j.session_id === "string") sessionID = j.session_id;
  if (j && typeof j.cwd === "string" && j.cwd) cwd = j.cwd;
} catch {
  /* no/invalid stdin */
}
if (!sessionID) process.exit(0); // no session identity — no-op

// Best-effort git branch for the roster label.
let branch = "";
try {
  branch = execFileSync("git", ["rev-parse", "--abbrev-ref", "HEAD"], {
    windowsHide: true,
    cwd,
    stdio: "pipe",
    encoding: "utf8",
    timeout: 1500,
  }).trim();
} catch {
  /* not a git repo — ignore */
}

// CD-1000: announce with retry + ukar-core boot on first failure.
// a2a-session.js runs async at SessionStart — ukar-core may not be up yet.
// On first failure: attempt to start ukar-core, then retry up to 3 times.
{
  const startUkarScript = path.resolve(__dirname, "../start-ukar.sh");
  // CD-A2A-ANNOUNCE-UDS-TRUST: announce over the authenticated UDS (fallback TCP
  // loopback) via a2aClient so the server's peercred anchor authorizes the identity
  // (re)bind. A raw TCP announce cannot present a secret it only learns from the
  // response, so once enforcement is on it would be rejected for any identity that
  // already holds a credential. postTool returns the parsed entry, or null on failure.
  let entry = null;
  for (let attempt = 0; attempt < 3 && !entry; attempt++) {
    entry = a2aClient.postTool("agent.roster-announce", { session_id: sessionID, cwd, branch });
    if (!entry) {
      // start-ukar.sh is a POSIX script; on Windows the installer runs ukar-core as
      // a service (install-service.js), so the hook only retries there.
      if (attempt === 0 && process.platform !== "win32" && fs.existsSync(startUkarScript)) {
        try {
          execFileSync("bash", [startUkarScript, "--daemon"], { stdio: "pipe", timeout: 8000 });
        } catch { /* start failed — ignore */ }
      }
      // Backoff + jitter so concurrent sessions don't retry in lockstep (thundering herd).
      proc.sleepMs((attempt + 1 + Math.random()) * 1000);
    }
  }

  // CD-A2A-TERMINAL-CLONE-ALIAS: the announce fallback names at most ONE live
  // resident per workspace (session_roster.go aliasRowClaimableLocked) — a second
  // parallel session in the SAME workspace/cwd comes back with no alias (omitempty
  // in the JSON response) and would otherwise stay keyed by instance only: not
  // durable, not addressable by name. Self-name it "<workspace-id>-clone-<N>",
  // with N stable per PHYSICAL TERMINAL across restarts (registry in
  // ~/.ukar/sessions/clone-registry.json, keyed by tty/ppid) so the same terminal
  // always recovers the same clone number instead of racing for the next free one.
  if (entry && entry.workspace_id && !entry.alias) {
    try {
      const cloneAlias = require("./a2a-clone-alias.js");
      const alias = cloneAlias.cloneAlias(entry.workspace_id, cloneAlias.terminalKey());
      const renamed = a2aClient.postTool("agent.iam", { session_id: sessionID, alias });
      if (renamed && renamed.alias) entry = renamed;
    } catch { /* clone-alias failure — fail-open, session stays instance-keyed */ }
  }

  // CD-1279: after announcing, bootstrap this session's durable identity credential
  // over the authenticated UDS and cache it 0600, so subsequent iam/send present
  // X-Ukar-Identity-Secret once the server-side gate is enforced. The announce
  // response carries the server-resolved (workspace_id, alias). Fail-open when the
  // UDS is unavailable or the identity is unresolved.
  if (entry && entry.workspace_id && entry.alias) {
    try {
      a2aClient.bootstrapIdentity(sessionID, entry.workspace_id, entry.alias);
    } catch { /* bootstrap failure — fail-open */ }
  }
}

// CD-912: write per-session file keyed by PPID (= Claude Code PID) to eliminate
// race conditions when multiple sessions run concurrently. Each Claude Code
// instance has a unique PID so proxy files never overwrite each other.
// Legacy global file is also written for backward compat with older proxies.
try {
  const perSessionDir = path.join(os.homedir(), ".config", "ukar", "sessions");
  fs.mkdirSync(perSessionDir, { recursive: true });
  // Write by PPID (= Claude Code PID) — primary key used by a2a-receive.js.
  // Also write by PID as defensive fallback for shells where PPID chain is
  // indirect (e.g. launchctl, wrapper scripts) — CD-942.
  fs.writeFileSync(path.join(perSessionDir, String(process.ppid)), sessionID, "utf8");
  fs.writeFileSync(path.join(perSessionDir, String(process.pid)), sessionID, "utf8");
  // CD-1163: coordination file keyed by CLAUDE_CODE_SESSION_ID (env shared by hooks + MCP)
  // so the MCP injects the SAME session_id the roster has — immune to ppid/global drift.
  const ccid = process.env.CLAUDE_CODE_SESSION_ID;
  if (ccid) {
    const byCcDir = path.join(os.homedir(), ".config", "ukar", "sessions-by-cc");
    fs.mkdirSync(byCcDir, { recursive: true });
    fs.writeFileSync(path.join(byCcDir, ccid), sessionID, "utf8");
  }
} catch {
  /* non-fatal */
}
try {
  fs.writeFileSync(path.join(os.homedir(), ".claude", "ukar-session-id"), sessionID, "utf8");
} catch {
  /* non-fatal */
}

// Launch the SSE idle-wake subscriber detached, once per session. The guard is
// a PID file per session (a2a-proc.js), so it works on Windows too.
try {
  const sub = path.resolve(__dirname, "a2a-subscribe.js");
  if (!proc.subscriberRunning(sessionID) && fs.existsSync(sub)) {
    // CD-A2A-DAEMON-LEAK: pass cwd (so the daemon announces a resolvable workspace,
    // not a cwd-less transient) and the Claude Code PID (process.ppid) so the daemon
    // can self-terminate when this session dies — preventing orphan ghost daemons.
    const child = spawn(process.execPath, [sub, sessionID, cwd, String(process.ppid)], {
      detached: true,
      stdio: "ignore",
      windowsHide: true,
    });
    if (child.pid) proc.recordSubscriber(sessionID, child.pid);
    child.unref();
  }
} catch {
  /* launch failed — ignore */
}

const additionalContext =
  `🆔 A2A: your session identity is session_id="${sessionID}". No env var holds it.\n` +
  `• agent.roster — list the online sessions\n` +
  `• agent.iam {session_id:"${sessionID}", alias:"<name>"} — give yourself a name\n` +
  `• another session sends to you with agent.send {agent_id:"${sessionID}" or alias, message:"..."}`;
process.stdout.write(
  JSON.stringify({ hookSpecificOutput: { hookEventName: "SessionStart", additionalContext } }),
);
process.exit(0);
