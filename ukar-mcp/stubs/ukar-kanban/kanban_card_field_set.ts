// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.card-field-set
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.card-field-set" as const;
/** Write a custom field value on a card. */
export interface Input {
  id: string;
  key: string;
  value: string;
  workspace_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
