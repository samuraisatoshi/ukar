// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.card-depends-on-remove
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.card-depends-on-remove" as const;
/** Remove a depends-on relationship from a card. Idempotent — removing an absent link is a no-op. */
export interface Input {
  id: string;
  depends_on: string;
  workspace_id?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
