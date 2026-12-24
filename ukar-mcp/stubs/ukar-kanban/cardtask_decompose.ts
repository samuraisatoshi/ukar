// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: cardtask.decompose
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "cardtask.decompose" as const;
/** RF-15: Decompose a Card into atomic CardTasks, each with a TaskContract. Supply explicit units for precise decomposition, or omit to derive one Task per AC. Returns the created tasks in draft status. */
export interface Input {
  /** Card to decompose */
  card_id: string;
  /** Target workspace to decompose into (default: caller's own workspace). Cross-workspace only allowed orchestrator→component within the same group (CD-ORCHOPS-B3). */
  workspace_id?: string;
  /** One entry per atomic task; if omitted, derived from Card AC */
  units?: {
    type?: "aggregate" | "class" | "interface";
    /** DDD module name */
    name: string;
    preconditions?: string[];
    postconditions?: string[];
    allowed_tools?: string[];
  }[];
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
