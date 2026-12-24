// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.epic-list
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.epic-list" as const;
/** List all epics. */
export type Input = Record<string, never>;

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
