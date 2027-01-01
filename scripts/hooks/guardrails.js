#!/usr/bin/env node
/**
 * UKAR Guardrails — PreToolUse hook for Claude Code.
 * Thin adapter: reads Claude stdin and delegates to shared policy engine.
 * See: scripts/lib/ukar-policy.js for policy definitions.
 *
 * Exits:
 *   0 → allow
 *   2 → block  (prints GOVERNANCE VIOLATION to stderr — CD-674)
 */

import { readFileSync, existsSync, writeFileSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { evaluatePolicy, evaluateWarnings } from "../lib/ukar-policy.js";
import { resolveWorkspaceSync } from "../lib/ukar-workspace-resolver.js";
import { annotateToolNames } from "../lib/ukar-tool-ref.js";
import { reportGovernanceViolationSync } from "../lib/ukar-mans-violation.js";


const CT_JSON = "Content-Type: application/json";

// ── Claude-specific warn-only policies (stderr only, never block) ─────────────

function warnUnmetACs(toolName, args) {
  const cmd = typeof args?.command === "string" ? args.command : null;
  if (toolName !== "Bash" || !cmd || !/\bgit\s+commit\b/.test(cmd)) return;
  const UKAR_BASE = `http://127.0.0.1:${process.env.UKAR_ADDR?.split(":")[1] ?? "6583"}`;
  try {
    const wsId = resolveWorkspaceSync(process.cwd());

    const raw = execFileSync("curl", [
      "-sf", "-X", "POST", `${UKAR_BASE}/tools/kanban.card-list`,
      "-H", CT_JSON, "-d", JSON.stringify({ status: "doing", workspace_id: wsId }),
    ], { stdio: "pipe", encoding: "utf8", timeout: 3000 });
    const doingCards = JSON.parse(raw).cards ?? [];
    const unmet = [];
    for (const card of doingCards) {
      const pending = (card.Criteria ?? []).filter((cr) => !cr.Met);
      if (pending.length > 0) unmet.push(`${card.id}: ${pending.length} AC(s) pending`);
    }
    if (unmet.length > 0) {
      process.stderr.write(annotateToolNames(
        `[guardrails] WARNING: unmet ACs on doing cards before commit:\n` +
        unmet.map((l) => `  ${l}`).join("\n") + "\n" +
        `  Mark ACs with: mcp__ukar-kanban__kanban_card-criteria-meet\n`,
      ));
    }
  } catch { /* fail-open */ }
}


function warnNoSession(toolName) {
  if (!toolName.startsWith("mcp__ukar-kanban__kanban_")) return;
  const SKIP = new Set([
    "mcp__ukar-kanban__kanban_next-step", "mcp__ukar-kanban__kanban_governance-validate",
    "mcp__ukar-kanban__kanban_governance-policies", "mcp__ukar-kanban__kanban_board-view",
    "mcp__ukar-kanban__kanban_board-stats",
  ]);
  if (SKIP.has(toolName)) return;
  const UKAR_BASE = `http://127.0.0.1:${process.env.UKAR_ADDR?.split(":")[1] ?? "6583"}`;
  try {
    const wsId = resolveWorkspaceSync(process.cwd());
    const sessionUrl = wsId
      ? `${UKAR_BASE}/tools/context.session-list?workspaceId=${encodeURIComponent(wsId)}`
      : `${UKAR_BASE}/tools/context.session-list`;
    const raw = execFileSync("curl", ["-sf", sessionUrl], { stdio: "pipe", encoding: "utf8", timeout: 2000 });
    const sessions = JSON.parse(raw);
    const active = Array.isArray(sessions) ? sessions.filter((s) => s.Status === "active") : [];
    if (active.length === 0) {
      process.stderr.write(
        "[guardrails] WARNING: No active context session — run context-session-start before kanban operations.\n",
      );
    }
  } catch { /* fail-open */ }
}


// CD-ORACLE-PRECHECK-NUDGE: suggest workspace_kb-search/rag_oracle-search
// before heavy manual code exploration (Explore agent dispatch, or a grep/rg
// sweep over internal/ or src/) — this session's own retrospective audit
// found the mandatory sequence documented in scripts/hooks/context/topology.md
// ("workspace_kb-search → workspace_tip-search → rag_oracle-search →
// implementar") gets skipped in practice; a boot-time text block read once
// isn't enough over a long session. Never blocks (stderr only, like
// warnUnmetACs/warnNoSession above); fires at most once per session via a
// flag file, so it nudges instead of nagging.
const INVESTIGATION_PROMPT_RE = /investig|mapeia|localiza|explore|leia o c[oó]digo|onde (fica|est[aá])|assinatura/i;

function isExploreDispatch(toolName, args) {
  if (toolName !== "Agent") return false;
  const subagentType = args?.subagent_type;
  if (subagentType === "Explore") return true;
  if (!subagentType || subagentType === "general-purpose") {
    const prompt = typeof args?.prompt === "string" ? args.prompt : "";
    return INVESTIGATION_PROMPT_RE.test(prompt);
  }
  return false;
}

function isHeavyGrep(toolName, args) {
  if (toolName !== "Bash") return false;
  const cmd = typeof args?.command === "string" ? args.command : "";
  return /\b(grep|rg)\b/.test(cmd) && /\b(internal|src)\//.test(cmd);
}

function nudgeOraclePrecheck(toolName, args, sessionId) {
  if (!isExploreDispatch(toolName, args) && !isHeavyGrep(toolName, args)) return;
  try {
    const key = sessionId || process.env.UKAR_SESSION_ID || "no-session";
    const flagPath = join(tmpdir(), `ukar-oracle-nudge-${key}.flag`);
    if (existsSync(flagPath)) return;
    writeFileSync(flagPath, String(Date.now()));
    process.stderr.write(
      "[oracle-precheck-nudge] Before you explore by hand, use workspace_kb-search or rag_oracle-search. " +
      "The docs can already hold the answer. This hint shows one time for each session.\n",
    );
  } catch { /* fail-open: a missed nudge is harmless, a crash here is not */ }
}


// Native-tool→MCP redirect and search-before-read nudges now live in the shared
// WARN tier (ukar-policy.js: WARN_POLICIES/evaluateWarnings), emitted in main()
// so both clients share one source of truth (CD-GUARDRAIL-WARN-TIER-CONSOLIDATE).


// ── Main ──────────────────────────────────────────────────────────────────────

function main() {
  let payload;
  try {
    payload = JSON.parse(readFileSync("/dev/stdin", "utf8"));
  } catch { process.exit(0); }

  const toolName = typeof payload?.tool_name === "string" ? payload.tool_name : "";
  const args = payload?.tool_input ?? {};
  const sessionId = typeof payload?.session_id === "string" ? payload.session_id : "";

  const roots = Array.isArray(payload?.workspace_roots)
    ? payload.workspace_roots.filter((root) => typeof root === "string" && root)
    : [];
  const event = { client: "claude-code", toolName, args, cwd: roots[0] || process.cwd() };

  // Warn-only hooks (Claude-specific)
  warnUnmetACs(toolName, args);
  warnNoSession(toolName);
  nudgeOraclePrecheck(toolName, args, sessionId);

  // Shared efficiency nudges (warn-only, both clients) — ukar-policy.js WARN tier.
  // Gated on an UKAR workspace so the generic find/awk nudge never fires in other
  // projects' Claude Code sessions (the shared hook is global).
  if (resolveWorkspaceSync(process.cwd())) {
    for (const w of evaluateWarnings(event)) {
      process.stderr.write(`[ukar-efficiency] ${w.message} (${w.id})\n`);
    }
  }

  // Shared blocking policy evaluation
  const violations = evaluatePolicy(event);

  if (violations.length > 0) {
    process.stderr.write(
      `GOVERNANCE VIOLATION:\n${violations.map((v) => `[${v.id}] ${v.message}`).join("\n")}\n`,
    );
    const first = violations[0];
    reportGovernanceViolationSync({
      sessionId,
      policyId: first.id,
      gateType: "guardrails",
      toolName,
      summary: first.message,
      detail: violations.map((v) => `[${v.id}] ${v.message}`).join("; "),
      cwd: event.cwd,
    }).finally(() => process.exit(2));
    return;
  }

  process.exit(0);
}

main();
