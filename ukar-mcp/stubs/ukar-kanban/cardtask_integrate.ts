// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: cardtask.integrate
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "cardtask.integrate" as const;
/** Transition all validated CardTasks for a card to integrated. Returns 409 if any task is not yet validated. */
export interface Input {
  /** Parent card ID whose tasks should be integrated. */
  card_id: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
