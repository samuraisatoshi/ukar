// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: swarm.start
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "swarm.start" as const;
/** Start a swarm worker for a card branch. runId groups this worker with every other worker of the same swarm run (CD-SWARM-RUN-AGGREGATE) — reuse the same runId across swarm.start/complete/fail for all workers of one run. */
export interface Input {
  workerId: string;
  branch: string;
  runId: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
