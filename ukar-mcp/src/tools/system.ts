/**
 * System ops MCP tool definitions — forwards execution/ops endpoints to
 * ukar-core. Extracted from kanban.ts in EP-070 W3; registered under the
 * ukar-system profile. Thin forwards only (core endpoints unchanged).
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

/** Number of system ops tools registered. */
export const SYSTEM_TOOL_COUNT = 5;

/** Registers system ops tools on `server`. */
export function registerSystemTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  // system.bash — forwards to core endpoint 'workspace-bash' (name kept core-side)
  server.registerTool(
    "system.bash",
    {
      description:
        "Execute a shell command or claude-code prompt in a PTY session (real PTY via creack/pty). " +
        "Streams sanitized output via broker SSE when stream_to_broker=true. " +
        "Supports interactive auto-confirmation for y/n prompts via auto_confirm. " +
        "Cloud env vars (GOOGLE_CLOUD_PROJECT, CLOUDSDK_ACTIVE_CONFIG_NAME) are injected " +
        "when workspace_id + env resolve a registered cloud project. " +
        "Returns exit code, output SHA-256 (never raw output), and duration ms.",
      inputSchema: {
        workspace_id: z.string().optional(),
        mode: z.enum(["shell", "claude-code"]).default("shell"),
        command: z.string().optional(),
        prompt: z.string().optional(),
        env: z.string().optional(),
        workdir: z.string().optional(),
        timeout_ms: z.number().int().min(1000).max(1800000).optional(),
        auto_confirm: z.boolean().optional(),
        stream_to_broker: z.boolean().default(true),
        capture_output: z.boolean().optional(),
        agent_id: z.string().optional(),
      },
    },
    fwd("workspace-bash"),
  );

  server.registerTool(
    "bash-analyze",
    {
      description:
        "Static analysis of a bash/shell script for security issues (OWASP A03: injection, hardcoded creds, " +
        "curl|bash), portability problems (bashisms, shebang), and best-practice violations. " +
        "Optionally delegates to shellcheck if available. " +
        "Returns {findings, score (0-100), summary, shellcheck_ran}.",
      inputSchema: {
        content: z.string().describe("Raw script content to analyze (required)."),
        script_path: z.string().optional().describe("File path for display purposes only."),
        checks: z
          .array(z.enum(["security", "portability", "best_practice"]))
          .optional()
          .describe("Categories to run (default: all)."),
      },
    },
    fwd("bash-analyze"),
  );

  server.registerTool(
    "healthcheck",
    {
      description:
        "Check UKAR system health: PostgreSQL connectivity, Ollama availability, " +
        "MCP config path, and broker port. " +
        "Returns {status: healthy|degraded|unhealthy, components: {pg, ollama, mcp, broker}, checked_at}. " +
        "Always returns HTTP 200 — use status field to assess health.",
      inputSchema: {},
    },
    async (_input: unknown): Promise<CallToolResult> =>
      toResult(await client.callToolGet("healthcheck")),
  );

  server.registerTool(
    "bootstrap",
    {
      description:
        "One-time (idempotent) UKAR bootstrap: detects runtime environment, validates DATABASE_URL, " +
        "checks PG schema migrations, and ensures default workspace configuration. " +
        "Requires DATABASE_URL env var. Returns {status, steps:[{name,ok,detail}], warnings, app_env}.",
      inputSchema: {},
    },
    async (_input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("bootstrap", {})),
  );
}

