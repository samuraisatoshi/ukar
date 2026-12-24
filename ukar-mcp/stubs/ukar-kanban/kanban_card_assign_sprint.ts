// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.card-assign-sprint
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.card-assign-sprint" as const;
/** Assign a card to a sprint. */
export interface Input {
  id: string;
  sprint_id: string;
  workspace_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
