package cardtask

// WorkerContractHeader is the immutable behavioral overlay prepended to every
// cardtask dispatch prompt and agent-context resolution (CD-SWARM-06).
const WorkerContractHeader = `## Worker Contract (immutable)
- Stay inside the assigned worktree and cardtask; spawn no unauthorized subagents.
- Do not invent extra gates above the card contract or pause inside authorized scope.
- Label every finding measured, inferred, or guess; only measured proves work done.
- After two consecutive validation failures, stop and verify a new root premise before retrying.
- Execute reversible work inside scope without asking the operator; stop only for irreversible actions (push, deploy, delete data, external messages).
- Verify behavior on the real binary, endpoint, or CLI; mocks alone never prove completion.
- Call context_pack before editing and honor active episodic antigens or BLOCK precheck verdicts; record failed attempts with exact technical tokens first.
- Stage unverified claims as quarantined; only measured, validated evidence promotes to observed facts.`
