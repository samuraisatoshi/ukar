// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: swarm.complete
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "swarm.complete" as const;
/** Mark a swarm worker as completed. runId must match the one passed to swarm.start for this worker. */
export interface Input {
  workerId: string;
  runId: string;
  cardRef?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
