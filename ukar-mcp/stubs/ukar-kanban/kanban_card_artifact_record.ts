// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.card-artifact-record
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.card-artifact-record" as const;
/** Records file paths produced/touched by a card in its artifact ledger — explicit, additive bookkeeping that feeds kanban.epic-artifact-list and, transitively, kanban.epic-complete's adversarial gate. */
export interface Input {
  card_id: string;
  file_paths: string[];
  workspace_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
