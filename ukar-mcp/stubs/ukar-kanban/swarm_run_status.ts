// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: swarm.run-status
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "swarm.run-status" as const;
/** List active swarm runs (cross-session): {runId, port, workers, terminalWorkers, sealed} for every run with a live opencode serve process and/or known workers. A run can appear with only some fields populated if its server and its worker-tracking are transiently out of sync. */
export type Input = Record<string, never>;

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
