// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: cardtask.create
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "cardtask.create" as const;
/** Create a new CardTask: an atomic unit of work decomposed from a parent Card (RF-15). Returns the created task in draft status. */
export interface Input {
  /** Unique task ID, e.g. CT-001 */
  id: string;
  /** Parent Card ID for traceability */
  card_id: string;
  /** Target workspace to create the task in (default: caller's own workspace). Cross-workspace only allowed orchestrator→component within the same group (CD-ORCHOPS-B3). */
  workspace_id?: string;
  contract: {
    /** Concise statement of the Card's goal (only Card context the teammate sees) */
    card_summary: string;
    /** DDD boundary kind */
    unit_type: "aggregate" | "class" | "interface";
    /** Fully-qualified module name, e.g. domain/cardtask.CardTask */
    unit_name: string;
    preconditions?: string[];
    postconditions?: string[];
    invariants_ref?: string[];
    acceptance_criteria?: string[];
    /** Task IDs that must reach validated before dispatch */
    dependencies?: string[];
    /** Minimum tool subset for teammate (RF-16) */
    allowed_tools?: string[];
  };
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
