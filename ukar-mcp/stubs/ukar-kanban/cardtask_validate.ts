// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: cardtask.validate
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "cardtask.validate" as const;
/** Evaluate a teammate's delivery for a CardTask against the parent Card's acceptance criteria. If approved: transitions task → validated and sets validated_at. If rejected: keeps task in doing and stores the divergence report. */
export interface Input {
  /** Task ID (must be in doing status). */
  id: string;
  /** true if the delivery satisfies all criteria. */
  approved: boolean;
  /** Evidence text from the teammate. */
  report?: string;
  /** Card criterion descriptions that were not met. */
  violated_criteria?: string[];
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
