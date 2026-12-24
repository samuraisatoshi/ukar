/**
 * workspace-bash-async tools — background PTY execution with polling.
 *
 * Tools (5) — MCP names (ukar-system):
 *   system.bash-async  — submit command, returns job_id immediately
 *   system.bash-status — poll job status/exit_code
 *   system.bash-output — tail log output
 *   system.bash-cancel — bulk cancel job_ids[]
 *   system.bash-list   — list jobs for a workspace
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

export const WORKSPACE_BASH_ASYNC_TOOL_COUNT = 5;

export function registerWorkspaceBashAsyncTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "system.bash-async",
    {
      description:
        "Submit a shell command for background execution. Returns {job_id, status} immediately — does not block. Poll with system.bash-status, read output with system.bash-output.",
      inputSchema: {
        command:      z.string().min(1).describe("Shell command to execute"),
        workspace_id: z.string().optional().describe("Workspace context"),
        env:          z.string().optional().describe("Extra env vars (KEY=VALUE newline-separated)"),
        workdir:      z.string().optional().describe("Working directory override"),
      },
    },
    fwd("workspace.bash-async"),
  );

  server.registerTool(
    "system.bash-status",
    {
      description:
        "Poll the status of a background bash job. Returns {job_id, status, exit_code, log_path, started_at, finished_at}. status: pending|running|done|failed|cancelled.",
      inputSchema: {
        job_id:       z.string().describe("Job ID returned by system.bash-async"),
        workspace_id: z.string().optional().describe("Workspace the job was submitted under. Pass the exact value used in system.bash-async. This avoids a false 404 when it differs from the workspace bound to this session."),
      },
    },
    fwd("workspace.bash-status"),
  );

  server.registerTool(
    "system.bash-output",
    {
      description:
        "Return the last N lines of a background job log. Returns {lines, truncated}.",
      inputSchema: {
        job_id:       z.string().describe("Job ID"),
        lines:        z.number().int().min(1).max(5000).optional().describe("Max lines to return (default 200)"),
        workspace_id: z.string().optional().describe("Workspace the job was submitted under. Pass the exact value used in system.bash-async. This avoids a false 404 when it differs from the workspace bound to this session."),
      },
    },
    fwd("workspace.bash-output"),
  );

  server.registerTool(
    "system.bash-cancel",
    {
      description:
        "Cancel one or more running background bash jobs. Sends SIGTERM then SIGKILL. Returns {cancelled, not_found}.",
      inputSchema: {
        job_ids:      z.array(z.string()).min(1).describe("List of job IDs to cancel"),
        workspace_id: z.string().optional().describe("Workspace the jobs were submitted under. Pass the exact value used in system.bash-async. This avoids a false not_found when it differs from the workspace bound to this session."),
      },
    },
    fwd("workspace.bash-cancel"),
  );

  server.registerTool(
    "system.bash-list",
    {
      description:
        "List recent background bash jobs for a workspace. Returns {jobs, total}.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Filter by workspace (all if omitted)"),
        limit:        z.number().int().min(1).max(200).optional().describe("Max results (default 50)"),
      },
    },
    fwd("workspace.bash-list"),
  );
}
