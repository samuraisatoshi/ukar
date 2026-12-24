/**
 * On-demand SDLC playbook and atomic principle documents served as MCP
 * ResourceTemplates: ukar://playbooks/{type} and ukar://principles/{id} (CD-SWARM-05).
 */

export const WORK_TYPES = [
  "feature",
  "bug-fix",
  "refactoring",
  "investigation",
  "perf",
  "security",
  "formal-spec",
  "shipping",
] as const;

export type WorkType = (typeof WORK_TYPES)[number];

export const PLAYBOOK_DOCS: Record<WorkType, string> = {
  feature: [
    "# Playbook: feature",
    "1. ontology-scope-check (required): Verify scope doc, criteria, and ontology capability links.",
    "2. vertical-slice (required): Implement minimal hexagonal slice with unit tests.",
    "3. real-surface-proof (required, evidence=measured): Verify running binary, endpoint, or CLI.",
    "4. principle-citation (required): Cite at least one principle and the decision it changed.",
  ].join("\n"),
  "bug-fix": [
    "# Playbook: bug-fix",
    "1. repro-before-fix (required): Reproduce the failure with a failing test or trace before patching.",
    "2. minimal-fix (required): Fix the root cause without unrelated refactoring.",
    "3. real-surface-proof (required, evidence=measured): Confirm reproduction passes on the real surface.",
    "4. principle-citation (required): Cite at least one principle and the decision it changed.",
  ].join("\n"),
  refactoring: [
    "# Playbook: refactoring",
    "1. characterization-tests (required): Confirm existing behavior passes before structural edits.",
    "2. subtract-before-add (required): Remove dead complexity before adding abstractions.",
    "3. real-surface-proof (required, evidence=measured): Verify tests, archtest, and build stay green.",
    "4. principle-citation (required): Cite at least one principle and the decision it changed.",
  ].join("\n"),
  investigation: [
    "# Playbook: investigation",
    "1. reproduce-symptoms (required): Record exact inputs, outputs, and observed failure mode.",
    "2. measured-root-cause (required, evidence=measured): Anchor root cause in logs, traces, or code lines.",
    "3. principle-citation (required): Cite at least one principle and the decision it changed.",
  ].join("\n"),
  perf: [
    "# Playbook: perf",
    "1. baseline-measured (required, evidence=measured): Capture baseline latency, memory, or throughput first.",
    "2. delta-verified (required, evidence=measured): Compare post-change metrics against baseline.",
    "3. real-surface-proof (required, evidence=measured): Confirm no regression on functional tests.",
    "4. principle-citation (required): Cite at least one principle and the decision it changed.",
  ].join("\n"),
  security: [
    "# Playbook: security",
    "1. threat-boundary (required): Identify trust boundary, caller identity, and failure mode.",
    "2. fail-closed-negative-test (required): Add tests proving unauthorized or malformed inputs fail closed.",
    "3. real-surface-proof (required, evidence=measured): Verify live rejection on the running surface.",
    "4. principle-citation (required): Cite at least one principle and the decision it changed.",
  ].join("\n"),
  "formal-spec": [
    "# Playbook: formal-spec",
    "1. positive-model (required): Check safe, liveness, and trace models in Spock with zero warnings.",
    "2. negative-mutations (required): Prove every safety invariant fails on a broken mutation.",
    "3. z3-induction-proof (required, evidence=measured): Run spock prove to verify SMT induction obligations.",
    "4. principle-citation (required): Cite at least one principle and the decision it changed.",
  ].join("\n"),
  shipping: [
    "# Playbook: shipping",
    "1. patch-id-anchoring (required): Compute git patch-id --stable for each commit in the stack.",
    "2. independent-judge (required): Record an Author!=Judge verdict for each patch ID.",
    "3. real-surface-proof (required, evidence=measured): Verify the compiled binary, endpoint, or CLI live.",
    "4. contiguous-bottom-up-land (required): Land only the contiguous PASS prefix from the base.",
    "5. rollback-backup (required): Archive the prior binary and config before any live cutover.",
    "6. principle-citation (required): Cite at least one principle and the decision it changed.",
  ].join("\n"),
};

export const PRINCIPLE_DOCS: Record<string, string> = {
  "attack-the-premise":
    "# attack-the-premise\nAfter two consecutive failures sharing one assumption, stop retrying. Form and test a new root premise with measured evidence before a third attempt.",
  "prove-it-works":
    "# prove-it-works\nVerify the real artifact (endpoint, CLI, binary, or database), never a mock or proxy alone. Tag verification evidence as measured.",
  "subtract-before-add":
    "# subtract-before-add\nDelete dead code, duplicate paths, or unused flags before introducing new abstractions.",
  "boundary-discipline":
    "# boundary-discipline\nValidate inputs, permissions, and workspace scope at trust boundaries. Fail closed on missing or unsafe values.",
  "separate-before-serializing":
    "# separate-before-serializing\nIsolate parallel workers in separate git worktrees and task scopes before integrating shared state.",
  "encode-lessons-in-structure":
    "# encode-lessons-in-structure\nPromote recurring failures into types, tests, archtest rules, or gates instead of passive prose notes.",
  "guard-the-context-window":
    "# guard-the-context-window\nSearch before reading, read narrow slices, and keep responses slim. Load depth resources only on demand.",
  "measured-evidence-only":
    "# measured-evidence-only\nLabel every claim as measured, inferred, or guess. Only measured evidence satisfies review and premise-check gates.",
  "never-block-on-the-human":
    "# never-block-on-the-human\nExecute reversible work inside scope without asking. Stop only for irreversible actions (push, deploy, delete data, external messages) or product decisions no experiment can settle.",
  "sequence-verifiable-units":
    "# sequence-verifiable-units\nBreak multi-step work into small verifiable units. Verify each unit green before starting the next commit or release.",
  "minimize-reader-load":
    "# minimize-reader-load\nPrefer flat control flow, small cohesive files, and clear names. Collapse single-caller wrappers that add indirection without clarity.",
  "unslop":
    "# unslop\nRemove dead code, filler prose, and narration comments before review. Report only concise, measured facts and exact evidence.",
};

export function getPlaybookDoc(type: string): string | null {
  const key = type.trim().toLowerCase() as WorkType;
  return PLAYBOOK_DOCS[key] ?? null;
}

export function getPrincipleDoc(id: string): string | null {
  const key = id.trim().toLowerCase();
  return PRINCIPLE_DOCS[key] ?? null;
}
