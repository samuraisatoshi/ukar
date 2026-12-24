// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.sprint-swap
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.sprint-swap" as const;
/** Swap cards in an active sprint's frozen scope: removes remove_card_id (must be ready/backlog status) and assigns add_card_id. Writes a swap_note to the removed card. Only works on active sprints. */
export interface Input {
  sprint_id: string;
  remove_card_id: string;
  add_card_id: string;
  reason?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
