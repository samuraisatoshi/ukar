// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.fast-track
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.fast-track" as const;
/** One-shot card create+groom via Ollama. Generates scope doc + AC in a single call (~90% token savings vs manual grooming). */
export interface Input {
  /** New card title. */
  title: string;
  /** Epic ID (e.g. EP-021). */
  epic_id?: string;
  /** Card priority. */
  priority?: "high" | "medium" | "low";
  /** Ollama model override. */
  ollama_model?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
