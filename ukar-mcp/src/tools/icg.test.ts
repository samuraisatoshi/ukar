/**
 * Tests for registerICGTools (CD-ORACLE-STALE-BACKLOG-CLEANUP-T07).
 *
 * This file had zero test coverage before — the wiring gap for
 * icg.entity-refresh-status (real Go handler, never registered as an MCP
 * tool) went unnoticed for that reason among others. Covers the tool count
 * and the newly-wired tool's forwarding; does not attempt exhaustive
 * coverage of the other 42 pre-existing tools.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { registerICGTools, ICG_TOOL_COUNT } from "./icg.js";
import type { CoreClient } from "../coreClient.js";

type ToolEntry = {
  name: string;
  config: { description?: string; inputSchema?: Record<string, { isOptional: () => boolean }> };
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
    (name: string, config: unknown, handler: unknown) => {
      tools.set(name, {
        name,
        config: config as ToolEntry["config"],
        handler: handler as (
          input: Record<string, unknown>,
        ) => Promise<CallToolResult>,
      });
      return {} as ReturnType<typeof server.registerTool>;
    },
  );

  registerICGTools(server, client);
  return { tools, mockCallTool };
}

describe("total tool count", () => {
  it("ICG_TOOL_COUNT is 47", () => {
    expect(ICG_TOOL_COUNT).toBe(47);
  });

  it("registerICGTools registers exactly 47 tools", () => {
    const { tools } = setup();
    expect(tools.size).toBe(47);
    expect(tools.has("icg.entity-refresh-status")).toBe(true);
  });
});

describe("icg.entity-refresh-status", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards entity_id as POST /tools/icg.entity-refresh-status", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      id: "entity-1",
      metadata: { _observed: { status: "READY" }, _observed_at: "2026-08-22T23:00:00Z" },
    });

    const result = await tools.get("icg.entity-refresh-status")!.handler({ entity_id: "entity-1" });

    expect(mockCallTool).toHaveBeenCalledWith("icg.entity-refresh-status", { entity_id: "entity-1" });
    expect(result.isError).toBeFalsy();
    expect(JSON.parse((result.content[0] as { text: string }).text)).toMatchObject({
      id: "entity-1",
    });
  });

  it("propagates missing entity_id error as isError", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "entity_id is required" }],
    });

    const result = await tools.get("icg.entity-refresh-status")!.handler({});

    expect(result.isError).toBe(true);
  });
});

describe("graph correction tools (CD-ICG-MCP-CORRECTION-SURFACE)", () => {
  const names = ["icg.entity-delete", "icg.edge-unlink", "icg.entity-retype"];
  beforeEach(() => vi.resetAllMocks());

  it("registers all three", () => {
    const { tools } = setup();
    for (const name of names) expect(tools.has(name)).toBe(true);
  });

  it("makes the reason mandatory and says they change the graph record only", () => {
    const { tools } = setup();
    for (const name of names) {
      const cfg = tools.get(name)!.config;
      expect(cfg.inputSchema?.reason, `${name} must take a reason`).toBeDefined();
      expect(cfg.inputSchema!.reason.isOptional(), `${name} reason must be required`).toBe(false);
      expect(cfg.description, `${name} description`).toMatch(/graph record only/);
      expect(cfg.description, `${name} description`).toMatch(/never touched/);
    }
  });

  it("keeps cascade and workspace_id optional on entity-delete, and defaults to refusing", () => {
    const { tools } = setup();
    const cfg = tools.get("icg.entity-delete")!.config;
    expect(cfg.inputSchema!.cascade.isOptional()).toBe(true);
    expect(cfg.inputSchema!.workspace_id.isOptional()).toBe(true);
    expect(cfg.description).toMatch(/refuses while the entity still has edges/);
  });

  it("forwards entity-delete untouched, including cascade", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ entity_id: "prod:bucket:x", edges_removed: [], children_detached: [] });
    const input = { id: "prod:bucket:x", reason: "duplicate", cascade: true, workspace_id: "W1" };

    const result = await tools.get("icg.entity-delete")!.handler(input);

    expect(mockCallTool).toHaveBeenCalledWith("icg.entity-delete", input);
    expect(result.isError).toBeFalsy();
  });

  it("surfaces a refusal because links remain as an error result", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "still has 2 edge(s) [e1, e2]; call again with cascade=true" }],
    });

    const result = await tools.get("icg.entity-delete")!.handler({ id: "prod:bucket:x", reason: "r" });

    expect(result.isError).toBe(true);
    expect((result.content[0] as { text: string }).text).toContain("e1, e2");
  });

  it("forwards edge-unlink and entity-retype untouched", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ ok: true });
    const unlink = { id: "e1", reason: "gone", workspace_id: "W1" };
    const retype = { id: "prod:bucket:x", type_id: "dataset", new_id: "prod:dataset:x", reason: "wrong type" };

    await tools.get("icg.edge-unlink")!.handler(unlink);
    await tools.get("icg.entity-retype")!.handler(retype);

    expect(mockCallTool).toHaveBeenNthCalledWith(1, "icg.edge-unlink", unlink);
    expect(mockCallTool).toHaveBeenNthCalledWith(2, "icg.entity-retype", retype);
  });
});
