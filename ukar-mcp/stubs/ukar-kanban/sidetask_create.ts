// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: sidetask-create
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "sidetask-create" as const;
/** Record an operational decision or plan a standalone system task.

Decision log (during card work): set decision to WHAT was chosen — all fields required.
System task (standalone ops, no card needed): category=operational — decision is optional.

Examples of system tasks: RAG reindex, domain map reset, DB migration run.
The server rejects titles that look like product deliverables — use a kanban card instead. */
export interface Input {
  /** Short description of the decision or situation */
  title: string;
  /** Category (default: operational) */
  category?: "governance" | "merge" | "config" | "debug" | "memory" | "operational";
  /** WHY this situation arose or why the task is needed */
  reason: string;
  /** WHAT was decided — optional for category=operational */
  decision?: string;
  /** HOW it will be executed (tools, commands, approach) */
  action: string;
  /** WHAT is expected to happen */
  expected_outcome: string;
  /** Kanban card that originated this (e.g. CD-341) */
  parent_card?: string;
  /** Epic context (e.g. EP-044) */
  epic_id?: string;
  /** Active sprint (e.g. SP-034) */
  sprint_id?: string;
  /** Session identifier for context restore */
  session_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
