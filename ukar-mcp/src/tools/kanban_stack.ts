/**
 * MCP tools for Author!=Judge patch-id stack verdicts (CD-HOS-02).
 */

import { type McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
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

export const KANBAN_STACK_TOOL_COUNT = 2;

export function registerKanbanStackTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  server.registerTool(
    "kanban.patch-verdict-record",
    {
      description: "Record an independent Author!=Judge verdict anchored on a git patch-id --stable.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace ID"),
        card_id: z.string().optional().describe("Card ID linked to the commit"),
        commit_sha: z.string().describe("Git commit SHA"),
        patch_id: z.string().describe("Stable git patch-id"),
        author_id: z.string().describe("Identity of the commit author"),
        judge_id: z.string().describe("Distinct identity of the independent verifier"),
        author_vendor: z.string().optional().describe("Author model vendor"),
        judge_vendor: z.string().optional().describe("Verifier model vendor"),
        verdict: z.enum(["PASS", "ISSUES", "BLOCKED"]).describe("Independent verdict"),
        live_proof: z.string().optional().describe("Measured live verification evidence (required for PASS)"),
        evidence_ref: z.string().optional().describe("Link or log reference"),
      },
    },
    fwd("kanban.patch-verdict-record"),
  );

  server.registerTool(
    "kanban.stack-verify",
    {
      description: "Evaluate the contiguous bottom-up verified ceiling of base..head using patch-id verdicts.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace ID"),
        base: z.string().describe("Base git ref"),
        head: z.string().optional().describe("Head git ref (default HEAD)"),
        repo_dir: z.string().optional().describe("Repository path"),
      },
    },
    fwd("kanban.stack-verify"),
  );
}
