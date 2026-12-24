// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.board-gc
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.board-gc" as const;
/** Identify and optionally discard stale kanban cards. Use dry_run=true to preview candidates before committing. */
export interface Input {
  /** Card IDs to evaluate for garbage collection. */
  card_ids: string[];
  /** If true, only report candidates without discarding (default true). */
  dry_run?: boolean;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
