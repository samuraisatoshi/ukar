// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.gate-run
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.gate-run" as const;
/** Execute a governance gate check for a card phase. */
export interface Input {
  card_id: string;
  phase: string;
  name: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
