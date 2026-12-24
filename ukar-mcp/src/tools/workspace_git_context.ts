/**
 * workspace.set-git-context  — bind a workspace as the active git target for a session
 * workspace.get-git-context  — return the currently bound git workspace for a session
 * workspace.resolve-path     — resolve a file path to its owning workspace (multi-signal)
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

export function registerWorkspaceGitContextTools(server: McpServer, client: CoreClient): void {
  // ── workspace.set-git-context ──────────────────────────────────────────
  server.registerTool(
    "workspace.set-git-context",
    {
      description: "Bind a workspace as the active git target for a session. Call before any git / PR operations to ensure they target the correct repo.",
      inputSchema: {
        session_id: z.string().describe("Active context session ID"),
        workspace_id: z.string().optional().describe("Workspace ID to bind as git target. Omit or pass empty string to clear."),
      },
    },
    async ({ session_id, workspace_id }) => {
      return toResult(
        await client.callTool("workspace.set-git-context", { session_id, workspace_id: workspace_id ?? "" })
      );
    }
  );

  // ── workspace.get-git-context ──────────────────────────────────────────
  server.registerTool(
    "workspace.get-git-context",
    {
      description: "Return the workspace currently bound as the git target for a session, including ADO coordinates.",
      inputSchema: {
        session_id: z.string().describe("Active context session ID"),
      },
    },
    async ({ session_id }) => {
      return toResult(
        await client.callToolGet("workspace.get-git-context", { session_id })
      );
    }
  );

  // ── workspace.resolve-path ─────────────────────────────────────────────
  server.registerTool(
    "workspace.resolve-path",
    {
      description: "Resolve a file path (absolute or relative) to its owning workspace using multi-signal scoring. Returns the workspace when unambiguous, or disambiguation_required=true with ranked candidates when ambiguous.",
      inputSchema: {
        path: z.string().describe("File path to resolve (absolute or relative)"),
        session_id: z.string().optional().describe("Session ID — contributes session.git_workspace_id signal"),
        card_workspace_id: z.string().optional().describe("Workspace ID from the active kanban card"),
        rag_hits: z.array(z.object({ workspace_id: z.string(), score: z.number() })).optional().describe("RAG metadata hits for additional scoring signal"),
      },
    },
    async ({ path, session_id, card_workspace_id, rag_hits }) => {
      return toResult(
        await client.callTool("workspace.resolve-path", {
          path,
          session_id: session_id ?? "",
          card_workspace_id: card_workspace_id ?? "",
          rag_hits: rag_hits ?? [],
        })
      );
    }
  );
}
