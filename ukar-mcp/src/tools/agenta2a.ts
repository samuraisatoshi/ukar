/**
 * Agent-to-Agent (A2A) task MCP tools (CD-395).
 *
 * Tools (4):
 *   task.submit  — submit a new A2A task to an agent
 *   task.get     — get the current state of an A2A task
 *   task.message — append a multi-turn message to an active task
 *   task.cancel  — cancel an active A2A task
 *
 * Thin HTTP forwarders over ukar-core; no business logic.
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
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

/** Number of tools registered by registerAgentA2ATools. */
export const AGENT_A2A_TOOL_COUNT = 4;

/** Registers A2A task tools on `server`. */
export function registerAgentA2ATools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "task.submit",
    {
      description:
        "Submit a new A2A task to an agent. Returns task_id and initial status.",
      inputSchema: {
        agent_id: z.string().describe("Agent profile ID to assign the task to"),
        prompt: z.string().describe("Initial user prompt / task description"),
      },
    },
    fwd("a2a.task.send"),
  );

  server.registerTool(
    "task.get",
    {
      description:
        "Get the current state of an A2A task including status, history, and artifacts.",
      inputSchema: {
        task_id: z.string().describe("Task UUID"),
      },
    },
    fwd("a2a.task.get"),
  );

  server.registerTool(
    "task.message",
    {
      description:
        "Append a multi-turn message to an active A2A task and re-deliver to the agent.",
      inputSchema: {
        task_id: z.string().describe("Task UUID"),
        role: z.enum(["user", "agent", "tool"]).describe("Message role"),
        content: z.string().describe("Message content"),
      },
    },
    fwd("a2a.task.message"),
  );

  server.registerTool(
    "task.cancel",
    {
      description: "Cancel an active A2A task (submitted or working).",
      inputSchema: {
        task_id: z.string().describe("Task UUID"),
      },
    },
    fwd("a2a.task.cancel"),
  );
}
