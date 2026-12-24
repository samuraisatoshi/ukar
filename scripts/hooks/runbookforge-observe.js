#!/usr/bin/env node
/**
 * UKAR Runbookforge Observe — PostToolUse hook for Claude Code
 * (CD-RUNBOOKFORGE-NATIVE-BASH-CAPTURE).
 *
 * Fires after a Bash tool call and forwards the raw command to the runbookforge
 * detector via POST /tools/runbookforge.observe, so NATIVE Bash ops (which bypass
 * ukar-core's system_bash) feed the same auto-capture loop as system_bash ops.
 *
 * The Go endpoint owns EVERYTHING that matters: workspace resolution (by cwd),
 * the eligibility gate, secret-free normalization and persistence. This hook
 * reimplements none of it — it only does a cheap noise pre-filter so it does not
 * POST every trivial `ls`/`git status`, and it is strictly fail-open.
 *
 * Reads stdin: { tool_name, tool_input, tool_response, workspace_roots, ... }
 * Exits 0 ALWAYS — a hook error must never block or delay the Bash tool, and this
 * runs globally (in projects without an ukar-core too), so every failure path is
 * swallowed.
 */

import { readFileSync } from "node:fs";
import { execFileSync } from "node:child_process";

const UKAR_URL = process.env.UKAR_URL ?? "http://127.0.0.1:6583";

// Cheap noise pre-filter — NOT the normalizer and NOT the authoritative
// eligibility gate (both live in Go). Only forwards commands that could be a
// substantial inline op; the Go side makes the real decision.
function worthForwarding(cmd) {
  if (typeof cmd !== "string" || cmd.length < 24) return false;
  return cmd.includes("<<") || /\s-[ce]\b/.test(cmd) || cmd.includes("\n");
}

// Skip on an explicit failure signal in tool_response; unknown shapes proceed
// (fail-toward-capture — a repeat plus the human promotion gate protect against
// the rare failing op).
function failed(resp) {
  return !!(resp && typeof resp === "object" &&
    (resp.success === false || resp.is_error === true || resp.interrupted === true));
}

function main() {
  let payload;
  try {
    payload = JSON.parse(readFileSync("/dev/stdin", "utf8"));
  } catch {
    process.exit(0);
  }
  try {
    if (payload?.tool_name !== "Bash") process.exit(0);
    const cmd = payload?.tool_input?.command;
    if (!worthForwarding(cmd)) process.exit(0);
    if (failed(payload?.tool_response)) process.exit(0);

    const roots = Array.isArray(payload?.workspace_roots)
      ? payload.workspace_roots.filter((r) => typeof r === "string" && r)
      : [];
    const cwd = roots[0] || process.cwd();

    // occurrence_id: prefer the tool_use_id when present (better idempotency);
    // otherwise omit and let the Go endpoint generate one per observation.
    const body = { command: cmd, cwd };
    if (typeof payload?.tool_use_id === "string" && payload.tool_use_id) {
      body.occurrence_id = payload.tool_use_id;
    }

    execFileSync("curl", [
      "-sf", "-X", "POST", `${UKAR_URL}/tools/runbookforge.observe`,
      "-H", "Content-Type: application/json", "--data-binary", "@-",
    ], { input: JSON.stringify(body), stdio: ["pipe", "pipe", "pipe"], timeout: 2000 });
  } catch {
    // fail-open: ukar-core absent, wrong project, timeout, network — never block Bash.
  }
  process.exit(0);
}

main();
