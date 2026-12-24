// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.agent-context-resolve
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.agent-context-resolve" as const;
/** Combined profile+artifacts lookup by kind: kind=epic returns {kind, profile, artifacts:[]} (artifacts always empty — the ledger is card-scoped); kind=card returns {kind, profile, artifacts} via kanban.agent-profile-resolve + kanban.card-artifact-list. Cross-workspace target (workspace_id different from the caller's) requires group membership — 403 otherwise. */
export interface Input {
  kind: "epic" | "card";
  /** Required when kind=epic. */
  epic_id?: string;
  /** Required when kind=card. */
  card_id?: string;
  /** Target workspace; defaults to the caller's own. */
  workspace_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
