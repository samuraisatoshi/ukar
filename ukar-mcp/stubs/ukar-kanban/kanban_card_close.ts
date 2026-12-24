// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.card-close
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.card-close" as const;
/** Close and archive a completed card. */
export interface Input {
  id: string;
  workspace_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
