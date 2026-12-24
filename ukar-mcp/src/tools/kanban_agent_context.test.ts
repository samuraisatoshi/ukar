/**
 * Tests for registerKanbanAgentContextTools (CD-KANBAN-AGENT-PROFILE-MCP-WIRING-GAP).
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, it, expect, vi, beforeEach } from "vitest";
import {
  registerKanbanAgentContextTools,
  KANBAN_AGENT_CONTEXT_TOOL_COUNT,
} from "./kanban_agent_context.js";
import type { CoreClient } from "../coreClient.js";

type ToolEntry = {
  name: string;
  handler: (input: Record<string, unknown>) => Promise<CallToolResult>;
};

function setup(): {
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

  registerKanbanAgentContextTools(server, client);
  return { tools, mockCallTool };
}

describe("total tool count", () => {
  it("KANBAN_AGENT_CONTEXT_TOOL_COUNT is 7", () => {
    expect(KANBAN_AGENT_CONTEXT_TOOL_COUNT).toBe(7);
  });

  it("registerKanbanAgentContextTools registers exactly 7 tools", () => {
    const { tools } = setup();
    expect(tools.size).toBe(7);
    expect(tools.has("kanban.agent-profile-epic-set")).toBe(true);
    expect(tools.has("kanban.agent-profile-card-set")).toBe(true);
    expect(tools.has("kanban.agent-profile-resolve")).toBe(true);
    expect(tools.has("kanban.agent-context-resolve")).toBe(true);
    expect(tools.has("kanban.card-artifact-record")).toBe(true);
    expect(tools.has("kanban.card-artifact-list")).toBe(true);
    expect(tools.has("kanban.epic-artifact-list")).toBe(true);
  });
});

describe("forwarding", () => {
  beforeEach(() => vi.resetAllMocks());

  it("kanban.agent-profile-epic-set forwards epic_id + fields", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue(true);

    await tools.get("kanban.agent-profile-epic-set")!.handler({
      epic_id: "EP-102",
      skills: ["go"],
      dos: ["write tests"],
    });

    expect(mockCallTool).toHaveBeenCalledWith("kanban.agent-profile-epic-set", {
      epic_id: "EP-102",
      skills: ["go"],
      dos: ["write tests"],
    });
  });

  it("kanban.agent-context-resolve forwards kind + ids", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ kind: "card", profile: {}, artifacts: [] });

    const result = await tools.get("kanban.agent-context-resolve")!.handler({
      kind: "card",
      card_id: "CD-XXX",
    });

    expect(mockCallTool).toHaveBeenCalledWith("kanban.agent-context-resolve", {
      kind: "card",
      card_id: "CD-XXX",
    });
    expect(result.isError).toBeFalsy();
  });

  it("kanban.epic-artifact-list propagates errors as isError", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "epic_id is required" }],
    });

    const result = await tools.get("kanban.epic-artifact-list")!.handler({});

    expect(result.isError).toBe(true);
  });
});
