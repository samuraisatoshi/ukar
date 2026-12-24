// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.board-wip
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.board-wip" as const;
/** Show work-in-progress summary across all cards. */
export interface Input {
  workspace_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
