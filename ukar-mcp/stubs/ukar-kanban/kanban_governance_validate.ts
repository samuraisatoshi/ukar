// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.governance-validate
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.governance-validate" as const;
/** Validate that a card satisfies all governance requirements. */
export interface Input {
  card_id: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
