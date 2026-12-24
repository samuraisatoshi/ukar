/**
 * Reflexion MCP tool — structured reasoning via Ollama producer-reviewer cycles
 * (the Reflexion technique). Forwards to ukar-core /tools/reflexion. Registered
 * under the ukar-workspace profile (decision/reasoning support). Renamed from
 * think-about-it in CD-665.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) {
    return { isError: true, content: r.content } as CallToolResult;
  }
  return {
    content: [{ type: "text" as const, text: JSON.stringify(r) }],
  } as CallToolResult;
}

/** Number of reflexion tools registered. */
export const REFLEXION_TOOL_COUNT = 1;

/** Registers the reflexion tool on `server`. */
export function registerReflexionTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  server.registerTool(
    "reflexion",
    {
      description:
        "Reflexion technique: structured reasoning via Ollama producer-reviewer cycles. " +
        "Producer generates analysis (analysis, pros, cons, recommendation, confidence_score). " +
        "Reviewer critiques (ACCEPT/REVISE/REJECT) and iterates up to max_cycles. " +
        "Returns final session with cycles_run and final_verdict.",
      inputSchema: {
        question: z.string().describe("The question or decision to analyze (required)."),
        context: z
          .record(z.string(), z.string())
          .optional()
          .describe("Optional key-value context enrichment passed to the producer prompt."),
        model: z
          .string()
          .optional()
          .describe("Ollama model name (default: gpt-oss). Options: gpt-oss, gemma4, llama3.2."),
        max_cycles: z
          .number()
          .int()
          .min(0)
          .max(5)
          .optional()
          .describe("Max producer-reviewer cycles (0 = default 3, max 5)."),
      },
    },
    fwd("reflexion"),
  );
}

