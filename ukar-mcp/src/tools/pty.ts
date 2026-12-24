import { z } from "zod";
import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CoreClient } from "../coreClient.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";

function toResult(r: unknown): CallToolResult {
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

export const PTY_TOOL_COUNT = 5;

/** Registers interactive PTY session tools on `server` (ukar-kanban profile). */
export function registerPtyTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  server.registerTool(
    "pty.session-start",
    {
      description:
        "Start an interactive PTY session. command must be one of: sh, bash, zsh, python3, node. " +
        "Provide context (what this session does) and expected_result (expected output) so that " +
        "pty.session-read with summarize=true can interpret output via local Ollama. Returns session_id.",
      inputSchema: {
        workspace_id: z.string().optional(),
        command: z.string(),
        context: z.string().optional().describe("Human description of what this session does (used for Ollama summarization)"),
        expected_result: z.string().optional().describe("Expected output description (used for Ollama summarization verdict)"),
        ttl_minutes: z.number().int().positive().optional().describe("Session TTL in minutes. Overrides global default (120 min). Use for long ops: 180 for deploy, 5 for health checks."),
      },
    },
    fwd("pty.session-start"),
  );


  server.registerTool(
    "pty.session-write",
    {
      description: "Send data (keystrokes / commands) to a running PTY session stdin.",
      inputSchema: {
        session_id: z.string(),
        data: z.string(),
      },
    },
    fwd("pty.session-write"),
  );

  server.registerTool(
    "pty.session-read",
    {
      description:
        "Drain buffered output from a PTY session (non-blocking, up to 64 KiB). " +
        "Set summarize=true to invoke local Ollama (gpt-oss) for interpretation: " +
        "returns {raw, summary, verdict: ok|warn|error} using the session's context and expected_result.",
      inputSchema: {
        session_id: z.string(),
        summarize: z.boolean().optional().describe("When true, calls Ollama to summarize output and return {raw, summary, verdict}"),
      },
    },
    fwd("pty.session-read"),
  );


  server.registerTool(
    "pty.session-close",
    {
      description: "Terminate a PTY session and release its resources (idempotent).",
      inputSchema: { session_id: z.string() },
    },
    fwd("pty.session-close"),
  );

  server.registerTool(
    "pty.session-list",
    {
      description: "List active PTY sessions, optionally filtered by workspace_id.",
      inputSchema: { workspace_id: z.string().optional() },
    },
    fwd("pty.session-list"),
  );
}
