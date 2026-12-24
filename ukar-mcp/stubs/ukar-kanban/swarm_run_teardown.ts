// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: swarm.run-teardown
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "swarm.run-teardown" as const;
/** Force-stop runId's shared opencode serve process even if it was never detected as naturally complete (e.g. a stuck run whose sole worker failed after the server started, so it never sealed). Requires registrationToken matching the server's UKAR_AGENT_TOKEN (same gate as agent.instances-kill) — fails closed with 503 if that token isn't configured. */
export interface Input {
  runId: string;
  registrationToken: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
