import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { registerVaultTools, VAULT_TOOL_COUNT } from "./vault.js";
import type { CoreClient } from "../coreClient.js";

type Registered = {
  config: { inputSchema: Record<string, unknown> };
  handler: (input: Record<string, unknown>) => Promise<CallToolResult>;
};

function setup() {
  const mockCallTool = vi.fn().mockResolvedValue({ ok: true });
  const client = {
    callTool: mockCallTool,
    health: vi.fn().mockResolvedValue(true),
  } as unknown as CoreClient;

  const tools = new Map<string, Registered>();
  const server = new McpServer({ name: "test", version: "0.0.0" });
  vi.spyOn(server, "registerTool").mockImplementation(
    (name: string, config: unknown, handler: unknown) => {
      tools.set(name, {
        config: config as { inputSchema: Record<string, unknown> },
        handler: handler as (input: Record<string, unknown>) => Promise<CallToolResult>,
      });
      return {} as ReturnType<typeof server.registerTool>;
    },
  );

  registerVaultTools(server, client);
  return { tools, mockCallTool };
}

describe("registerVaultTools workspace_id support", () => {
  beforeEach(() => vi.resetAllMocks());

  it("registers all 10 vault tools with optional workspace_id in schema", () => {
    const { tools } = setup();
    expect(tools.size).toBe(VAULT_TOOL_COUNT);
    for (const [name, entry] of tools.entries()) {
      expect(entry.config.inputSchema, `${name} should declare workspace_id`).toHaveProperty(
        "workspace_id",
      );
    }
  });

  it("forwards workspace_id on vault.list-documents", async () => {
    const { tools, mockCallTool } = setup();
    await tools.get("vault.list-documents")!.handler({
      folder: "12-Scope-Docs",
      workspace_id: "ukar-mcp-go",
    });
    expect(mockCallTool).toHaveBeenCalledWith("vault.list-documents", {
      folder: "12-Scope-Docs",
      workspace_id: "ukar-mcp-go",
    });
  });

  it("forwards workspace_id on vault.create-document", async () => {
    const { tools, mockCallTool } = setup();
    await tools.get("vault.create-document")!.handler({
      path: "12-Scope-Docs/TEST.md",
      body: "hello",
      workspace_id: "ukar-mcp-go",
    });
    expect(mockCallTool).toHaveBeenCalledWith("vault.create-document", {
      path: "12-Scope-Docs/TEST.md",
      body: "hello",
      workspace_id: "ukar-mcp-go",
    });
  });
});
