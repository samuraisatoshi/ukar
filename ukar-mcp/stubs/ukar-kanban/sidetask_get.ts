// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: sidetask-get
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "sidetask-get" as const;
/** Retrieve the full record of a side task by ID. */
export interface Input {
  /** Side task ID (e.g. ST-0001) */
  id: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
