/**
 * Gate MCP tool definitions — forwards POST /tools/gate.* to ukar-core.
 *
 * Tools (4):
 *   gate.run  — Execute a Dagger gate function; auto-pass/fail on exit code
 *   gate.pass — Manually mark a gate as passed
 *   gate.fail — Manually mark a gate as failed
 *   gate.skip — Manually mark a gate as skipped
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

/** Number of tools registered by registerGateTools. */
export const GATE_TOOL_COUNT = 4;

/** Registers all gate.* tools on `server`. */
export function registerGateTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "gate.run",
    {
      description:
        "Execute a Dagger gate module function and auto-pass/fail based on exit code. Returns {passed, output, duration_ms}.",
      inputSchema: {
        gate_id: z.string().min(1).describe("Unique identifier for this gate execution"),
        module: z.string().min(1).describe("Dagger module path (e.g. ./ci or github.com/org/module)"),
        function: z.string().min(1).describe("Dagger function name to invoke"),
        args: z.array(z.string()).optional().describe("Additional arguments passed to the function"),
      },
    },
    fwd("gate.run"),
  );

  server.registerTool(
    "gate.pass",
    {
      description: "Manually mark a gate as passed. Returns {status: 'passed', gate_id}.",
      inputSchema: {
        gate_id: z.string().min(1).describe("Gate identifier to mark as passed"),
        message: z.string().optional().describe("Optional pass message or evidence reference"),
      },
    },
    fwd("gate.pass"),
  );

  server.registerTool(
    "gate.fail",
    {
      description: "Manually mark a gate as failed. Returns {status: 'failed', gate_id}.",
      inputSchema: {
        gate_id: z.string().min(1).describe("Gate identifier to mark as failed"),
        reason: z.string().min(1).describe("Required reason for the failure"),
      },
    },
    fwd("gate.fail"),
  );

  server.registerTool(
    "gate.skip",
    {
      description: "Manually mark a gate as skipped. Returns {status: 'skipped', gate_id}.",
      inputSchema: {
        gate_id: z.string().min(1).describe("Gate identifier to skip"),
        justification: z.string().optional().describe("Optional justification for skipping"),
      },
    },
    fwd("gate.skip"),
  );
}
