#!/usr/bin/env node
/**
 * UKAR UserPromptSubmit skill-telemetry hook (CD-SKILLTELEMETRY-MCP-REPORT,
 * fonte A — the prioritized write path for EP-SKILL-USAGE-FEEDBACK).
 *
 * Detects a `<command-name>` tag in the submitted prompt — present whenever
 * the user invokes a Claude Code slash command — and records a skill
 * invocation via skilltelemetry_record-invocation (ukar-core HTTP tool
 * `skilltelemetry.record-invocation`). Outcome starts 'unknown' and is
 * settled later by the CD-SKILLTELEMETRY-DOMAIN-HOOK card/cardtask
 * lifecycle hooks (ResolveByCard/ResolveByCardTask) — this hook only ever
 * writes, never resolves.
 *
 * Fail-open, matching every other hook in this directory: a missing/offline
 * ukar-core, an unresolved workspace, or any parse error must never block
 * the user's prompt from proceeding. No stdout output is emitted on the
 * happy path — this hook has a side effect (the recorded invocation), not
 * additionalContext to inject.
 *
 * Fonte B (host-neutral fallback, documented — NOT implemented by this
 * card): UserPromptSubmit hooks are a Claude Code mechanism, not a
 * cross-host MCP convention. A host-neutral command (one meant to run
 * unmodified on hosts without hook support) MUST instead call
 * skilltelemetry_record-invocation itself, as the very first step of its
 * own command body, so invocation telemetry is still captured on hosts
 * where this hook cannot exist. See docs/oracle-guides/skilltelemetry-mcp-report.md.
 */

import { readFileSync } from "node:fs";
import { createRequire } from "node:module";

const a2aClient = createRequire(import.meta.url)("./a2a-client.js");

const CORE = process.env.UKAR_CORE_URL || "http://127.0.0.1:6583";

function payload() {
  try {
    return JSON.parse(readFileSync("/dev/stdin", "utf8"));
  } catch {
    return {};
  }
}

// curlPost reaches ukar-core through the shared client (no shell, works on
// Windows). It returns the parsed JSON, or null when ukar-core is offline.
function curlPost(tool, body) {
  return a2aClient.postTool(tool, body, { base: CORE, forceTCP: true, maxTime: 2 });
}

// Matches the `<command-name>foo-bar</command-name>` tag Claude Code injects
// into the prompt when the user invokes a slash command. Intentionally does
// NOT match `<command-message>`/`<command-args>` — only the name identifies
// which skill/command ran.
const COMMAND_NAME_RE = /<command-name>([^<]+)<\/command-name>/;

function detectSkillName(prompt) {
  if (typeof prompt !== "string") return "";
  const m = prompt.match(COMMAND_NAME_RE);
  return m ? m[1].trim() : "";
}

function main() {
  const p = payload();
  const skillName = detectSkillName(p.prompt);
  if (!skillName) {
    process.exit(0); // no command invoked this turn — nothing to record
  }

  const cwd = p.cwd || process.cwd();
  const ws = curlPost("workspace.info", { directory: cwd });
  if (!ws || !ws.ID) {
    process.exit(0); // ukar-core offline or workspace unresolved — fail-open
  }

  // card_id/card_task_id are deliberately left empty: correlating a slash
  // command with whichever card/cardtask happens to be "doing" right now is
  // unreliable (multiple cards can be in doing) and is explicitly out of
  // scope for this card (see CD-SKILLTELEMETRY-MCP-REPORT description —
  // the git-log-correlation signal is a separate, lower-priority card). An
  // invocation with neither association legitimately stays outcome=unknown
  // forever, which is not an error.
  curlPost("skilltelemetry.record-invocation", {
    workspace_id: ws.ID,
    skill_name: skillName,
  });

  process.exit(0);
}

main();

