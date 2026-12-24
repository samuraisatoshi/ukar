// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.epic-pause
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.epic-pause" as const;
/** Pause an in-progress epic back to backlog without completing or discarding it, releasing the G-1 single-in-progress slot. epic-start accepts a previously paused epic the same as any other backlog epic. */
export interface Input {
  id: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
