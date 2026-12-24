/**
 * Session Q&A MCP tool definitions — forwards POST /tools/qa_* to ukar-core.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/sessionqa.go.
 * Zero business logic: each handler is a thin callTool forward.
 *
 * Tools (5):
 *   qa_ask    — Ask a question in a Q&A channel
 *   qa_answer — Answer an open question
 *   qa_decide — Record a binding decision
 *   qa_list   — List Q&A entries in a channel
 *   qa_status — Get full details of a Q&A entry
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

/** Number of tools registered by registerSessionQaTools. */
export const SESSION_QA_TOOL_COUNT = 5;

/** Registers all qa_* tools on `server`. */
export function registerSessionQaTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  const tool = (
    name: string,
    description: string,
    inputSchema: z.ZodRawShape,
  ): void => {
    server.registerTool(name, { description, inputSchema }, fwd(name));
  };

  tool(
    "qa_ask",
    "Inter-agent compact protocol: send a structured question to a named agent via Q&A channel. " +
      "question MUST be ≤500 chars — use file_refs for long content. " +
      "Do NOT embed documents, bug reports, or code blocks in the question field.",
    {
      channel: z.string().describe("Topic name, lowercase-hyphen (e.g. 'project-sync')"),
      slug: z.string().describe("Short label for the question, lowercase-hyphen (e.g. 'auth-token-expiry')"),
      question: z.string().max(500).describe("Concise question ≤500 chars. For long context use file_refs."),
      target_agent: z.string().describe("Agent name who should answer (e.g. 'backend-agent')"),
      asked_by: z.string().describe("Your agentName from context-session-start"),
      file_refs: z
        .array(z.string().max(4096))
        .max(64)
        .optional()
        .describe("Absolute, normalized filesystem paths attached to the question (max 64 entries)"),
    },
  );

  tool(
    "qa_answer",
    "Inter-agent compact protocol: answer a pending question in a Q&A channel. " +
      "answer MUST be ≤500 chars — use file_refs for long content. " +
      "Transitions entry from open to answered.",
    {
      channel: z.string().describe("Channel name"),
      entry_id: z.string().describe("Entry ID (e.g. 'Q001-auth-token-expiry')"),
      answer: z.string().max(500).describe("Concise answer ≤500 chars. For long content use file_refs."),
      answered_by: z.string().describe("Your agentName"),
      file_refs: z
        .array(z.string().max(4096))
        .max(64)
        .optional()
        .describe("Absolute, normalized filesystem paths attached to the answer (max 64 entries)"),
    },
  );

  tool(
    "qa_decide",
    "Record the final decision for an answered Q&A entry. " +
      "Transitions status to 'decided'. Use this to formalize contracts agreed via Q&A.",
    {
      channel: z.string().describe("Channel name"),
      entry_id: z.string().describe("Entry ID"),
      decision: z.string().describe("The binding decision text"),
      decided_by: z.string().describe("Your agentName"),
      file_refs: z
        .array(z.string().max(4096))
        .max(64)
        .optional()
        .describe("Absolute, normalized filesystem paths attached to the decision (max 64 entries)"),
    },
  );

  tool(
    "qa_list",
    "List Q&A entries in a channel. Use to see all open questions pending your attention " +
      "or audit the full history.",
    {
      channel: z.string().describe("Channel name"),
      status: z
        .enum(["open", "answered", "decided"])
        .optional()
        .describe("Filter by status (omit for all)"),
    },
  );

  tool(
    "qa_status",
    "Get the full details of a single Q&A entry including question, answer, and decision.",
    {
      channel: z.string().describe("Channel name"),
      entry_id: z.string().describe("Entry ID (e.g. 'Q001-auth-token-expiry')"),
    },
  );
}
