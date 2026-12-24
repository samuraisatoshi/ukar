// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.sprint-create
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.sprint-create" as const;
/** Create a new sprint. */
export interface Input {
  id: string;
  workspace_id?: string;
  name: string;
  goal?: string;
  velocity_planned?: number;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
