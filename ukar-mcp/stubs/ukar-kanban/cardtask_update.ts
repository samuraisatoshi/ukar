// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: cardtask.update
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "cardtask.update" as const;
/** Update mutable fields of a CardTask (worktree_path, validation_report). */
export interface Input {
  id: string;
  worktree_path?: string;
  validation_report?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
