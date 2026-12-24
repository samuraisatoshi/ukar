// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.sprint-conflict-detect
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.sprint-conflict-detect" as const;
/** Detect whether a new demand conflicts with the current sprint goal. Fetches the sprint goal and uses LLM inference to return conflict_level (none/minor/major), reason, and actionable options. */
export interface Input {
  sprint_id: string;
  new_demand: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
