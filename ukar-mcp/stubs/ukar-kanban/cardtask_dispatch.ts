// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: cardtask.dispatch
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "cardtask.dispatch" as const;
/** Dispatch a ready CardTask to a teammate: provisions a git worktree, builds a minimal prompt (TaskContract only — no full Card description, no sibling Tasks), transitions the task to doing, and returns the worktree path + prompt. */
export interface Input {
  /** Task ID to dispatch (must be in ready status). */
  id: string;
  /** Target workspace to dispatch into (default: caller's own workspace). Cross-workspace only allowed orchestrator→component within the same group (CD-ORCHOPS-B2). */
  workspace_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
