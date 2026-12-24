// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.agent-profile-card-set
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.agent-profile-card-set" as const;
/** Sets (replaces wholesale) a card's own working context profile — skills/learnings/dos/donts specific to this card, layered on top of its epic's profile by kanban.agent-profile-resolve. */
export interface Input {
  card_id: string;
  workspace_id?: string;
  skills?: string[];
  learnings?: string[];
  dos?: string[];
  donts?: string[];
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
