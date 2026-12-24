// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.sprint-backlog
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.sprint-backlog" as const;
/** List the backlog of cards assigned to a sprint. */
export interface Input {
  id: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
