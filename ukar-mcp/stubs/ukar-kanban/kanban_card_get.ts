// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.card-get
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.card-get" as const;
/** Retrieve a kanban card by id. Pass workspace_id to resolve cards from workspaces other than the default. */
export interface Input {
  id: string;
  workspace_id?: string;
  format?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
