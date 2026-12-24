// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.card-array-op
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.card-array-op" as const;
/** Perform push/pop/remove operations on array fields of a card. */
export interface Input {
  id: string;
  array: string;
  op: string;
  value: string;
  index?: number;
  workspace_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
