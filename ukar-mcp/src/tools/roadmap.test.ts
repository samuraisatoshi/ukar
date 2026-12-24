/**
 * Tests for registerRoadmapTools.
 *
 * Strategy:
 *   - Spy on McpServer.registerTool to capture (name, config) pairs without
 *     connecting the server to a transport.
 *   - Assert the exact Zod inputSchema keys for the wire-contract-sensitive
 *     tools — this is the regression guard for CD-ROADMAP-ADDEPIC-CASING-BUG:
 *     the schema used to expose `epic_id`, silently ignored by the Go handler
 *     (which only ever accepted `epicId`), so every real call 400'd. Nothing
 *     on the Go side would ever catch a reintroduced snake_case regression
 *     here — this test is the only guard for the TS-side contract.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { describe, it, expect, vi } from "vitest";
import { registerRoadmapTools, ROADMAP_TOOL_COUNT } from "./roadmap.js";
import type { CoreClient } from "../coreClient.js";

type ToolEntry = { name: string; schemaKeys: string[] };

function setup(): Map<string, ToolEntry> {
  const client = { callTool: vi.fn(), health: vi.fn().mockResolvedValue(true) } as unknown as CoreClient;

  const tools = new Map<string, ToolEntry>();
  const server = new McpServer({ name: "test", version: "0.0.0" });
  vi.spyOn(server, "registerTool").mockImplementation(
    (name: string, config: unknown, _handler: unknown) => {
      const inputSchema = (config as { inputSchema?: Record<string, unknown> }).inputSchema ?? {};
      tools.set(name, { name, schemaKeys: Object.keys(inputSchema) });
      return {} as ReturnType<typeof server.registerTool>;
    },
  );

  registerRoadmapTools(server, client);
  return tools;
}

describe("registerRoadmapTools — registration count", () => {
  it(`registers exactly ${ROADMAP_TOOL_COUNT} tools`, () => {
    const tools = setup();
    expect(tools.size).toBe(ROADMAP_TOOL_COUNT);
  });
});

describe("registerRoadmapTools — roadmap.item-add-epic wire contract", () => {
  it("exposes epicId (camelCase), never epic_id — CD-ROADMAP-ADDEPIC-CASING-BUG regression", () => {
    const tools = setup();
    const tool = tools.get("roadmap.item-add-epic");
    expect(tool).toBeDefined();
    expect(tool!.schemaKeys.sort()).toEqual(["epicId", "id", "workspaceId"]);
    expect(tool!.schemaKeys).not.toContain("epic_id");
    expect(tool!.schemaKeys).not.toContain("itemId");
  });
});

describe("registerRoadmapTools — release-create wire contract", () => {
  it("exposes title/version, never name/targetDate", () => {
    const tools = setup();
    const tool = tools.get("roadmap.release-create");
    expect(tool).toBeDefined();
    expect(tool!.schemaKeys.sort()).toEqual(["description", "title", "version", "workspaceId"]);
  });
});
