// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.sprint-replan
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.sprint-replan" as const;
/** Partially close an active sprint for replanning. Closes the sprint recording actual velocity, returns carry_forward card IDs (non-done). Follow up: call kanban.sprint-create with a new goal, then assign carry-forward cards to the new sprint. */
export interface Input {
  id: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
