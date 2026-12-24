// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: cardtask.get
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "cardtask.get" as const;
/** Retrieve a CardTask by its ID including its full TaskContract. */
export interface Input {
  id: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
