// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.epic-approve
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.epic-approve" as const;
/** Approve an epic, optionally flagging human sign-off. */
export interface Input {
  id: string;
  by_human?: boolean;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
