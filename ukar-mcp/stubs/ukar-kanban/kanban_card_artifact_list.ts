// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.card-artifact-list
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.card-artifact-list" as const;
/** Lists the file paths recorded in a card's artifact ledger. */
export interface Input {
  card_id: string;
  workspace_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
