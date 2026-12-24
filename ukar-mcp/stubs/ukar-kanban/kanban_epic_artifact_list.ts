// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.epic-artifact-list
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.epic-artifact-list" as const;
/** Lists the file paths recorded across every card under an epic (union, via LedgerService.ListByEpic) — the full artifact ledger kanban.epic-complete's adversarial gate attacks against the epic's declared Sprint.Invariants. */
export interface Input {
  epic_id: string;
  workspace_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
