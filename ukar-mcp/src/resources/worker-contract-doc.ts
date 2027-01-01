/**
 * Canonical immutable worker contract served as MCP resource ukar://worker-contract (CD-HOS-01).
 * Mirrors internal/domain/cardtask/worker_contract.go verbatim.
 */

export const WORKER_CONTRACT_DOC = [
  "## Worker Contract (immutable)",
  "- Stay inside the assigned worktree and cardtask; spawn no unauthorized subagents.",
  "- Do not invent extra gates above the card contract or pause inside authorized scope.",
  "- Label every finding measured, inferred, or guess; only measured proves work done.",
  "- After two consecutive validation failures, stop and verify a new root premise before retrying.",
  "- Execute reversible work inside scope without asking the operator; stop only for irreversible actions (push, deploy, delete data, external messages).",
  "- Verify behavior on the real binary, endpoint, or CLI; mocks alone never prove completion.",
  "- Call context_pack before editing and honor active episodic antigens or BLOCK precheck verdicts; record failed attempts with exact technical tokens first.",
  "- Stage unverified claims as quarantined; only measured, validated evidence promotes to observed facts.",
].join("\n");
