#!/usr/bin/env node
/**
 * UKAR Kanban Gate Check — PreToolUse hook for Claude Code.
 * Thin adapter: reads Claude stdin and delegates to shared gate module.
 * See: scripts/lib/ukar-kanban-gate.js
 */

import { readFileSync } from "node:fs";
import { dirname } from "node:path";
import { checkGate, checkReviewGate, checkAntagonistGate, checkAdhocCoverageGate, checkICGGate, resolveWorkspaceId } from "../lib/ukar-kanban-gate.js";
import { reportGovernanceViolationSync } from "../lib/ukar-mans-violation.js";


const UKAR_BASE = `http://127.0.0.1:${process.env.UKAR_ADDR?.split(":")[1] ?? "6583"}`;
const MUTATION_TOOLS = new Set(["Write", "Edit"]);

(async () => {
  if (process.env.UKAR_RECOVERY_MODE === "1") {
    process.exit(0);
  }

  let payload;
  try {
    payload = JSON.parse(readFileSync("/dev/stdin", "utf8"));
  } catch { process.exit(0); }

  const toolName = payload?.tool_name ?? "";
  const cmd = payload?.tool_input?.command ?? "";

  const isMutation = MUTATION_TOOLS.has(toolName);
  const isGitCommit = toolName === "Bash" && /\bgit\s+commit\b/.test(cmd);
  // CardTask's real FSM (draft→ready→doing→validated→integrated) has no
  // "review" status — "validated" is the transition where a cardtask
  // actually claims its work is correct and complete, so that's the real
  // gate point (CD-KANBAN-GATE-CHECK-REVIEW-TRIGGER-DEAD; the old
  // to==="review" check could never fire, so checkReviewGate and
  // checkAntagonistGate below never ran in production).
  const isCardtaskMoveToValidated =
    toolName === "mcp__ukar-kanban__cardtask_move" &&
    payload?.tool_input?.to === "validated";

  const isCardMoveToDone =
    toolName === "mcp__ukar-kanban__kanban_card-move" &&
    payload?.tool_input?.to === "done";

  const isCardMoveToDoing =
    toolName === "mcp__ukar-kanban__kanban_card-move" &&
    payload?.tool_input?.to === "doing";

  if (!isMutation && !isGitCommit && !isCardtaskMoveToValidated && !isCardMoveToDone && !isCardMoveToDoing) process.exit(0);

  const roots = Array.isArray(payload?.workspace_roots)
    ? payload.workspace_roots.filter((root) => typeof root === "string" && root)
    : [];
  // filePath is the file the mutation actually targets (Write/Edit's own
  // tool_input.file_path). It is the most reliable workspace signal when
  // present — unlike workspace_roots (a Claude-Code-specific field some
  // clients never send) and process.cwd() (the HOOK PROCESS's own cwd,
  // which a client like OpenCode may spawn from a directory unrelated to
  // the file being edited, e.g. its own server install dir). Falls back to
  // workspace_roots/process.cwd() for tools with no file_path (Bash).
  const filePath = typeof payload?.tool_input?.file_path === "string" ? payload.tool_input.file_path : "";
  // repoRoot is the REAL project's working tree — never this script's own
  // location — so git-diff/go-test gates judge the session's actual repo,
  // not the UKAR repo (CD-KANBAN-GATE-WRONG-REPO-CWD: checkAntagonistGate used
  // to always diff the UKAR repo regardless of which project the session was
  // in, silently approving when UKAR was clean or refuting on unrelated UKAR
  // changes when it wasn't).
  const repoRoot = (filePath && dirname(filePath)) || roots[0] || process.cwd();
  let wsId = await resolveWorkspaceId({ ukarBase: UKAR_BASE, cwd: repoRoot });
  // CD-WORKSPACE-GLOBAL-PIN: a file outside every workspace (for example a
  // memory file under ~/.claude) is judged by the session folder's workspace.
  // ukar-core has no global workspace now, so without this the gate refused such
  // edits even in a session with a card in doing. No workspace from either
  // folder still ends in the no-doing-card refusal below (fail closed).
  const sessionRoot = roots[0] || process.cwd();
  if (!wsId && sessionRoot !== repoRoot) {
    wsId = await resolveWorkspaceId({ ukarBase: UKAR_BASE, cwd: sessionRoot });
  }


  const failAndReport = async (policyId, gateType, message, cardId = "") => {
    if (message) process.stderr.write(message + "\n");
    await reportGovernanceViolationSync({
      workspaceId: wsId,
      sessionId: typeof payload?.session_id === "string" ? payload.session_id : "",
      cardId,
      policyId,
      gateType,
      toolName,
      summary: message || policyId,
      cwd: repoRoot,
    });
    process.exit(2);
  };

  if (isCardtaskMoveToValidated) {
    const taskId = payload?.tool_input?.id ?? "";
    const review = await checkReviewGate({ ukarBase: UKAR_BASE, workspaceId: wsId, taskId, repoRoot });
    if (!review.allowed && review.message) { await failAndReport("review-gate", "kanban-gate", review.message, taskId); }

    const antagonist = await checkAntagonistGate({ ukarBase: UKAR_BASE, workspaceId: wsId, taskId, repoRoot });
    if (!antagonist.allowed && antagonist.message) { await failAndReport("antagonist-gate", "kanban-gate", antagonist.message, taskId); }

    const adhocCoverage = await checkAdhocCoverageGate({ ukarBase: UKAR_BASE, workspaceId: wsId, taskId, repoRoot });
    if (!adhocCoverage.allowed && adhocCoverage.message) { await failAndReport("coverage-gate", "kanban-gate", adhocCoverage.message, taskId); }

    process.exit(0);
  }

  if (isCardMoveToDone) {
    const cardId = payload?.tool_input?.id ?? "";
    const icg = await checkICGGate({ ukarBase: UKAR_BASE, workspaceId: wsId, cardId });
    if (!icg.allowed && icg.message) { await failAndReport("icg-gate", "kanban-gate", icg.message, cardId); }

    process.exit(0);
  }

  // A card move to doing has no gate here (the acvc hypothesis gate went with the
  // native acvc port, CD-ACVC-NATIVE-REMOVE).
  if (isCardMoveToDoing) process.exit(0);

  const { allowed, message } = await checkGate({ ukarBase: UKAR_BASE, workspaceId: wsId });

  if (!allowed && message) {
    await failAndReport("no-doing-card", "kanban-gate", message);
  }


  process.exit(0);
})();
