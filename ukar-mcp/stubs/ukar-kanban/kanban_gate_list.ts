// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.gate-list
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.gate-list" as const;
/** List all gates and their current status for a card. */
export interface Input {
  card_id: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
