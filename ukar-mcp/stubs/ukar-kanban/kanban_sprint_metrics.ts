// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.sprint-metrics
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.sprint-metrics" as const;
/** Return derived performance indicators for a sprint: duration_seconds (ClosedAt-StartedAt), planning_lead_time_seconds (StartedAt-CreatedAt), completion_rate (VelocityActual/VelocityPlanned). All metrics are computed from persisted fields — no extra data needed. */
export interface Input {
  id: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
