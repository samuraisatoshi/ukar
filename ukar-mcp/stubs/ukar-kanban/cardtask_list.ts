// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: cardtask.list
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "cardtask.list" as const;
/** List all CardTasks for a parent card, ordered by creation time. */
export interface Input {
  /** Parent Card ID to filter by */
  card_id: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
