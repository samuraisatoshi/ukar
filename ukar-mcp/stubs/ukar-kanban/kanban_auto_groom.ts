// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.auto-groom
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.auto-groom" as const;
/** Generate an agent-readable scope doc and suggested AC for a kanban card using Ollama. Replaces manual scope writing — output is dense plain text optimised for LLM agents. */
export interface Input {
  /** Card title. */
  title: string;
  /** Current card description. */
  description?: string;
  /** Epic title or context for better spec generation. */
  epic_context?: string;
  /** Ollama model override (default: server configured model). */
  ollama_model?: string;
}

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
