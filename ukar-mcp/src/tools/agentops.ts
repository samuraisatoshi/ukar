/**
 * Agentops MCP tool definitions — forwards POST /tools/agent.* to ukar-core.
 *
 * Tools (3):
 *   agent.think             — Structure a prompt into a formatted thinking block
 *   agent.smalltalk-toggle  — Enable or disable smalltalk mode
 *   agent.smalltalk-stats   — Get current smalltalk mode stats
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

/** Number of tools registered by registerAgentopsTools. */
export const AGENTOPS_TOOL_COUNT = 3;

/** Registers all agent.* tools on `server`. */
export function registerAgentopsTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "agent.think",
    {
      description:
        "Structure a prompt into a formatted <thinking> block for metacognitive reasoning. Returns the wrapped thought and timestamp. Stateless — no LLM call is made.",
      inputSchema: {
        prompt: z.string().min(1).describe("The thought or reasoning to structure"),
      },
    },
    fwd("agent.think"),
  );

  server.registerTool(
    "agent.smalltalk-toggle",
    {
      description:
        "Enable or disable smalltalk mode for the current server process. When enabled, casual conversational messages are tracked. Returns the updated state.",
      inputSchema: {
        enable: z.boolean().describe("true to enable smalltalk mode, false to disable"),
      },
    },
    fwd("agent.smalltalk-toggle"),
  );

  server.registerTool(
    "agent.smalltalk-stats",
    {
      description:
        "Get the current smalltalk mode state: whether it is enabled, the message count, and when it was last toggled.",
      inputSchema: {},
    },
    fwd("agent.smalltalk-stats"),
  );
}
