// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.agent-profile-epic-set
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.agent-profile-epic-set" as const;
/** Sets (replaces wholesale) an epic's working context profile — skills/learnings/dos/donts an agent should carry into any card under this epic. workspace_id defaults to the caller's resolved workspace when omitted. */
export interface Input {
  epic_id: string;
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
