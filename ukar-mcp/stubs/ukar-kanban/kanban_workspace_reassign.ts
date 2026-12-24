// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.workspace-reassign
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.workspace-reassign" as const;
/** Re-stamp the workspace of a tree of kanban entities (epics, sprints, cards) from a source workspace to a registered target workspace, atomically (EP-066 W2 / CD-685). Returns the per-kind counts moved. */
export interface Input {
  target_workspace_id: string;
  source_workspace_id?: string;
  epic_ids?: string[];
  sprint_ids?: string[];
  card_ids?: string[];
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
