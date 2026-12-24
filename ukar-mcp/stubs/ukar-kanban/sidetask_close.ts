// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: sidetask-close
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "sidetask-close" as const;
/** Close a side task by providing the actual outcome. actual_outcome is required — a side task closed without it provides no knowledge-base value. status defaults to 'done'; use 'abandoned' or 'failed' when appropriate. When status=failed, provide failure_analysis with the root cause and learning. */
export interface Input {
  /** Side task ID (e.g. ST-0001) */
  id: string;
  /** WHAT actually happened — required, cannot be empty */
  actual_outcome: string;
  /** Outcome status (default: done) */
  status?: "done" | "abandoned" | "failed";
  /** Root cause and learning — recommended when status=failed */
  failure_analysis?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
