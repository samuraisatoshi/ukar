// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: cardtask.move
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "cardtask.move" as const;
/** Transition a CardTask through its FSM lifecycle: draft→ready→doing→validated→integrated, or discard it (draft/ready/doing→discarded, reason required). Rejects invalid transitions with a clear error. */
export interface Input {
  id: string;
  /** Target FSM state */
  to: "ready" | "doing" | "validated" | "integrated" | "draft" | "discarded";
  /** Required when to="discarded" */
  reason?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
