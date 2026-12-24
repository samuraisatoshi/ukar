// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.agent-profile-resolve
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.agent-profile-resolve" as const;
/** Resolves a card's EFFECTIVE working profile (its own profile merged over its epic's, when set). Returns 404 when the card doesn't exist. */
export interface Input {
  card_id: string;
  workspace_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
