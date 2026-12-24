#!/usr/bin/env node
// scripts/hooks/handoff-on-exit.js — SessionEnd hook: auto-generates an UKAR
// handoff if the current workspace has none from the last 60 minutes.
//
// Wired to SessionEnd (not Stop, which fires every turn — see a2a-stop.js's
// comment on the same distinction) so this only runs on real session
// termination ("/exit", window close, etc.), matching this repo's existing
// SessionEnd hook (a2a-stop.js).
//
// Calls ukar-core directly over HTTP (curlPost, same pattern as
// ukar-session-context.js and a2a-stop.js) — a hook is a plain shell/node
// process with no agent/LLM available, so it cannot invoke the MCP tool the
// way a session normally would. handoff.generate itself does no LLM work
// server-side either (Content is stored verbatim; Summary is a mechanical
// truncation) — so the content this hook writes is a bare "Collected State"
// section (git log + pending markers, via collect_state:true), NOT the rich
// narrative an agent-driven /handoff-ukar produces. This is a safety net for
// an exit with no deliberate handoff, not a replacement for one.
//
// Fail-open throughout: ukar-core offline, workspace unresolved, or any HTTP
// error never blocks shutdown.
const fs = require("node:fs");
const a2aClient = require("./a2a-client.js");

const CORE = process.env.UKAR_CORE_URL || "http://127.0.0.1:6583";
const MAX_AGE_MS = 60 * 60 * 1000; // 60 minutes

// curlPost reaches ukar-core through the shared client (no shell, works on
// Windows). Null on any failure — also the expected 404 "no handoff yet" case.
function curlPost(tool, body, workspaceHeader) {
  return a2aClient.postTool(tool, body, {
    base: CORE,
    forceTCP: true,
    maxTime: 3,
    workspace: workspaceHeader || "",
  });
}

function main() {
  let payload = {};
  try {
    payload = JSON.parse(fs.readFileSync(0, "utf8"));
  } catch {
    /* no/invalid stdin */
  }
  const sessionID = typeof payload.session_id === "string" ? payload.session_id : "";
  const cwd = typeof payload.cwd === "string" && payload.cwd ? payload.cwd : process.cwd();
  if (!sessionID) process.exit(0);

  const ws = curlPost("workspace.info", { directory: cwd });
  if (!ws || !ws.ID) process.exit(0); // ukar-core offline or workspace unresolved

  const latest = curlPost("handoff.latest-summary", { workspace_id: ws.ID });
  if (latest && latest.created_at) {
    const ageMs = Date.now() - new Date(latest.created_at).getTime();
    if (ageMs >= 0 && ageMs < MAX_AGE_MS) process.exit(0); // recent handoff already exists
  }

  curlPost(
    "handoff.generate",
    {
      session_id: sessionID,
      content:
        "Auto-generated on session exit (handoff-on-exit.js SessionEnd hook) — no existing handoff within the last 60 minutes. See Collected State below for recent git log; no agent-authored narrative.",
      collect_state: true,
      workspace_root: cwd,
    },
    ws.ID,
  );
  process.exit(0);
}

main();
