// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.board-view
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.board-view" as const;
/** Render the kanban board for a workspace. */
export interface Input {
  workspace_id?: string;
  include_done?: boolean;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
