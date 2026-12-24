// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.card-assign
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.card-assign" as const;
/** Assign a card to an agent. */
export interface Input {
  id: string;
  agent: string;
  workspace_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
