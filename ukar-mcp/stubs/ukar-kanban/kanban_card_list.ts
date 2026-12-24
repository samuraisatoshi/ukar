// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.card-list
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.card-list" as const;
/** List kanban cards, optionally filtered by status, epic, sprint, or workspace. */
export interface Input {
  status?: string;
  epic_id?: string;
  sprint_id?: string;
  workspace_id?: string;
  include_done?: boolean;
  limit?: number;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
