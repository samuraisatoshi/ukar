// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.next-work
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.next-work" as const;
/** Return the unblocked frontier of the dependency graph, at CardTask granularity: tasks in status ready whose parent Card is workable and whose Card/Sprint/Contract dependencies are resolved, capped to remaining WIP capacity. Pull-based alternative to listing the backlog freely — use this instead of kanban_card-list to pick up the next safe unit of work. */
export interface Input {
  workspace_id?: string;
  /** When set, only tasks unassigned or already assigned to this agent are considered. */
  agent_name?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
