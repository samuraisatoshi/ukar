#!/usr/bin/env node
// scripts/hooks/a2a-receive.js — A2A auto-receive PULL hook (CD-754, CD-763, CD-906).
// On each tool use / prompt it (1) heartbeats this session into the A2A roster
// (CD-760) so it stays discoverable while active, and (2) drains THIS session's
// durable inbox (CD-753), injecting pending messages as additionalContext — so an
// agent sees what another sent without a human relaying it. Fail-open: never
// blocks tools.
//
// Identity (CD-763): the Claude Code session_id (from the hook stdin) IS the
// identity — no env var. The ukar-core endpoints derive the deterministic
// instanceID (uuid v5) from it, the same derivation the roster uses.
//
// Envelope metadata (CD-906): each message exposes sender_workspace, scope, and
// correlation_id when available in the envelope. See vault://KB/a2a-message-envelope.

const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");
const guard = require("./a2a-guard.js"); // CD-1274: untrusted-payload defense
const a2aClient = require("./a2a-client.js"); // CD-1279: identity credential header

function readStdin() {
  try {
    return fs.readFileSync(0, "utf8");
  } catch {
    return "";
  }
}

let event = "PreToolUse";
let sessionID = "";
let cwd = "";
try {
  const j = JSON.parse(readStdin());
  if (j && typeof j.hook_event_name === "string") event = j.hook_event_name;
  if (j && typeof j.session_id === "string") sessionID = j.session_id;
  if (j && typeof j.cwd === "string") cwd = j.cwd;
} catch {
  /* no/invalid stdin — keep defaults */
}

const agent = sessionID; // CD-897: identity is session_id only — UKAR_AGENT_NAME fallback removed
if (!agent) process.exit(0); // no session identity — no-op

// CD-949: debounce — only call ukar-core once per 2500ms to avoid HTTP burst
// during heavy filesystem scans (many consecutive tool calls).
const HEARTBEAT_INTERVAL_MS = 2500;
const hbFile = `/tmp/ukar-hb-${agent.slice(0, 8)}`;
try {
  const raw = fs.readFileSync(hbFile, "utf8");
  if (Date.now() - Number(raw) < HEARTBEAT_INTERVAL_MS) process.exit(0);
} catch {
  /* file absent = first call this session — always proceed */
}
try { fs.writeFileSync(hbFile, String(Date.now()), "utf8"); } catch { /* non-fatal */ }

// CD-1163: refresh the by-CC coordination file (env key shared with the MCP) so
// agent.send injects THIS session's real identity — not a stale/shared one.
try {
  const ccid = process.env.CLAUDE_CODE_SESSION_ID;
  if (ccid) {
    const byCcDir = path.join(os.homedir(), ".config", "ukar", "sessions-by-cc");
    fs.mkdirSync(byCcDir, { recursive: true });
    fs.writeFileSync(path.join(byCcDir, ccid), agent, "utf8");
  }
} catch { /* non-fatal */ }

// CD-1279: load this session's cached identity credential (if bootstrapped by
// a2a-session.js) so announce/drain can present X-Ukar-Identity-Secret once the
// server-side gate is enforced. Absent → header omitted (warn tolerates; enforce
// would reject, which is the intended signal that bootstrap did not happen).
const identity = a2aClient.readIdentity(agent);

// a2aPost reaches ukar-core over loopback TCP with the cached secret, through
// the shared client (no shell, works on Windows). Null on any failure.
function a2aPost(tool, payload) {
  return a2aClient.postTool(tool, payload, {
    forceTCP: true,
    secret: identity && identity.secret ? identity.secret : "",
  });
}

// Heartbeat: keep this session live in the roster while it is active (best-effort).
try {
  // CD-A2A-ANNOUNCE-UDS-TRUST: announce over the authenticated UDS (fallback TCP)
  // via a2aClient so the peercred anchor authorizes the rebind even when the local
  // credential cache is missing (a2aPost only attaches the secret when cached).
  a2aClient.postTool("agent.roster-announce", { session_id: agent, cwd: cwd || process.cwd() });
} catch {
  /* roster absent / offline — ignore */
}

const resp = a2aPost("agent.inbox-drain", { agent_id: agent });
if (!resp) process.exit(0); // ukar-core offline / endpoint absent — fail-open

const msgs = (resp && Array.isArray(resp.messages) && resp.messages) || [];
if (msgs.length === 0) process.exit(0); // nothing pending — no injection (gate)

// CD-1274: build the injected context via the A2A guard — every payload is
// framed as UNTRUSTED DATA (never instructions), injection patterns are
// hardened, and messages that request an action are human-gated.
const additionalContext = guard.buildContext(msgs);

process.stdout.write(
  JSON.stringify({ hookSpecificOutput: { hookEventName: event, additionalContext } }),
);
process.exit(0);
