// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.grooming-validate
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.grooming-validate" as const;
/** Validate the grooming quality of a kanban card. Runs the canonical grooming gate sequence: (1) SDD/TLA classification — determines whether the card requires a formal TLA+/TLC spec (sdd_tla_eval.requires_sdd_tla); (2) complexity_profile — measures scope and structural complexity to guide decomposition; (3) ac_completeness — evaluates Acceptance Criteria for coverage, testability, and format compliance; (4) suggested_tasks — decomposition hints (cardtask titles + intent) the agent can use to create cardtasks; (5) gate_created — true when a blocking gate was persisted on the card (either 'sdd-tla' gate when a formal spec is required, or 'ac-completeness' gate when AC are insufficient). Returns {card_id, groomed, sdd_tla_eval, complexity_profile, ac_completeness, suggested_tasks, gate_created, blocked}. blocked=true means the card MUST NOT advance to ready — either AC are incomplete or a formal specification is required before the card can be scheduled. This is the action recommended by kanban.governance-validate / kanban.next-step immediately after kanban.auto-groom during the grooming workflow. Requires Ollama to be available inside ukar-core (returns HTTP 503 when unavailable). Returns HTTP 404 when the card does not exist. */
export interface Input {
  /** Card ID to validate (e.g. CD-431). */
  card_id: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
