// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: swarm.run-seal
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "swarm.run-seal" as const;
/** Declare that runId's worker roster is final — no more swarm.start calls will be issued for this run. Required before the run can ever be detected as complete (CD-SWARM-RUN-AGGREGATE): call this once after starting the LAST worker of a run, otherwise the run appears complete as soon as its first worker finishes. Idempotent. */
export interface Input {
  runId: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
