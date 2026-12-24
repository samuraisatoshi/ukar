// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.sprint-update
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.sprint-update" as const;
/** Update mutable fields of a sprint (goal, name, velocity_planned). Only provided fields are overwritten — patch semantics. Active and planning sprints are allowed; closed sprints are rejected with 422. */
export interface Input {
  id: string;
  name?: string;
  goal?: string;
  velocity_planned?: number;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
