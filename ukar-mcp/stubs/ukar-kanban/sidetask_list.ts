// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: sidetask-list
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "sidetask-list" as const;
/** List side tasks with optional filters. Use category='operational' to list standalone system tasks. Use status='open' to find in-progress tasks for context restore. All filters are optional — omit for all records. */
export interface Input {
  /** Filter by status */
  status?: "open" | "done" | "abandoned" | "failed";
  /** Filter by category (e.g. 'operational' for system tasks) */
  category?: "governance" | "merge" | "config" | "debug" | "memory" | "operational";
  /** Filter by originating kanban card */
  parent_card?: string;
  /** Filter by sprint */
  sprint_id?: string;
  /** Filter by session */
  session_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
