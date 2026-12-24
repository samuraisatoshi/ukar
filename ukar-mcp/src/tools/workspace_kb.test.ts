/**
 * Tests for registerWorkspaceKBTools (CD-ORACLE-STALE-BACKLOG-CLEANUP-T03).
 *
 * This file had zero test coverage before — the wiring gap for
 * workspace.kb-oracle-escalate (real Go handler, never registered as an MCP
 * tool) went unnoticed for that reason among others. Covers the tool count
 * and the newly-wired tool's forwarding; does not attempt exhaustive
 * coverage of the other 9 pre-existing tools.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { registerWorkspaceKBTools, WORKSPACE_KB_TOOL_COUNT } from "./workspace_kb.js";
import type { CoreClient } from "../coreClient.js";

type ToolEntry = {
  name: string;
  handler: (input: Record<string, unknown>) => Promise<CallToolResult>;
};

function setupWorkspaceKB(): {
  tools: Map<string, ToolEntry>;
  mockCallTool: ReturnType<typeof vi.fn>;
} {
  const mockCallTool = vi.fn();
  const client = {
    callTool: mockCallTool,
    health: vi.fn().mockResolvedValue(true),
  } as unknown as CoreClient;

  const tools = new Map<string, ToolEntry>();
  const server = new McpServer({ name: "test", version: "0.0.0" });
  vi.spyOn(server, "registerTool").mockImplementation(
    (name: string, _config: unknown, handler: unknown) => {
      tools.set(name, {
        name,
        handler: handler as (
          input: Record<string, unknown>,
        ) => Promise<CallToolResult>,
      });
      return {} as ReturnType<typeof server.registerTool>;
    },
  );

  registerWorkspaceKBTools(server, client);
  return { tools, mockCallTool };
}

describe("total tool count", () => {
  it("WORKSPACE_KB_TOOL_COUNT is 10", () => {
    expect(WORKSPACE_KB_TOOL_COUNT).toBe(10);
  });

  it("registerWorkspaceKBTools registers exactly 10 tools", () => {
    const { tools } = setupWorkspaceKB();
    expect(tools.size).toBe(10);
    expect(tools.has("workspace.kb-oracle-escalate")).toBe(true);
  });
});

describe("workspace.kb-oracle-escalate", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards kb_id + workspace_id as POST /tools/workspace.kb-oracle-escalate", async () => {
    const { tools, mockCallTool } = setupWorkspaceKB();
    mockCallTool.mockResolvedValue({
      oracle_guide_path: "docs/oracle-guides/some-slug.md",
      rag_indexed: true,
      semantic_link_id: "link-1",
    });

    const result = await tools.get("workspace.kb-oracle-escalate")!.handler({
      kb_id: "kb-123",
      workspace_id: "UKAR",
    });

    expect(mockCallTool).toHaveBeenCalledWith("workspace.kb-oracle-escalate", {
      kb_id: "kb-123",
      workspace_id: "UKAR",
    });
    expect(result.isError).toBeFalsy();
    expect(JSON.parse((result.content[0] as { text: string }).text)).toMatchObject({
      oracle_guide_path: "docs/oracle-guides/some-slug.md",
    });
  });

  it("propagates already_escalated conflict as isError", async () => {
    const { tools, mockCallTool } = setupWorkspaceKB();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "already_escalated: docs/oracle-guides/some-slug.md" }],
    });

    const result = await tools.get("workspace.kb-oracle-escalate")!.handler({
      kb_id: "kb-123",
      workspace_id: "UKAR",
    });

    expect(result.isError).toBe(true);
  });
});
