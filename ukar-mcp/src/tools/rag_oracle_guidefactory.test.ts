/**
 * Tests for registerOracleGuideFactoryTools (EP-106 Wave 3, GF-T04).
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { registerOracleGuideFactoryTools, RAG_ORACLE_GUIDEFACTORY_TOOL_COUNT } from "./rag_oracle_guidefactory.js";
import type { CoreClient } from "../coreClient.js";

type ToolEntry = {
  name: string;
  handler: (input: Record<string, unknown>) => Promise<CallToolResult>;
};

function setupGuideFactory(): {
  tools: Map<string, ToolEntry>;
  mockCallTool: ReturnType<typeof vi.fn>;
  mockCallToolGet: ReturnType<typeof vi.fn>;
} {
  const mockCallTool = vi.fn();
  const mockCallToolGet = vi.fn();
  const client = {
    callTool: mockCallTool,
    callToolGet: mockCallToolGet,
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

  registerOracleGuideFactoryTools(server, client);
  return { tools, mockCallTool, mockCallToolGet };
}

describe("total tool count", () => {
  it("RAG_ORACLE_GUIDEFACTORY_TOOL_COUNT is 5", () => {
    expect(RAG_ORACLE_GUIDEFACTORY_TOOL_COUNT).toBe(5);
  });

  it("registerOracleGuideFactoryTools registers exactly 5 tools", () => {
    const { tools } = setupGuideFactory();
    expect(tools.size).toBe(5);
    expect(tools.has("oracle.guide-factory-run")).toBe(true);
    expect(tools.has("oracle.guide-factory-batch")).toBe(true);
    expect(tools.has("oracle.guide-factory-approve")).toBe(true);
    expect(tools.has("oracle.guide-factory-reject")).toBe(true);
    expect(tools.has("oracle.guide-factory-list")).toBe(true);
  });
});

describe("oracle.guide-factory-run", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards tool_name as POST /tools/oracle.guide-factory-run", async () => {
    const { tools, mockCallTool } = setupGuideFactory();
    mockCallTool.mockResolvedValue({ id: "tool-advisor-1", status: "pending_review", lint_passed: true });

    const result = await tools.get("oracle.guide-factory-run")!.handler({ tool_name: "tool-advisor" });

    expect(mockCallTool).toHaveBeenCalledWith("oracle.guide-factory-run", { tool_name: "tool-advisor" });
    expect(result.isError).toBeFalsy();
    expect(JSON.parse((result.content[0] as { text: string }).text)).toMatchObject({
      id: "tool-advisor-1",
      status: "pending_review",
    });
  });

  it("propagates callTool error as isError (e.g. no grounding)", async () => {
    const { tools, mockCallTool } = setupGuideFactory();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "guidefactory: no grounding for tool: totally-fake-tool" }],
    });

    const result = await tools.get("oracle.guide-factory-run")!.handler({ tool_name: "totally-fake-tool" });

    expect(result.isError).toBe(true);
  });
});

describe("oracle.guide-factory-batch", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards tool_names as POST /tools/oracle.guide-factory-batch", async () => {
    const { tools, mockCallTool } = setupGuideFactory();
    mockCallTool.mockResolvedValue({ processed: 2, enqueued: 1, errors: [{ tool_name: "totally-fake-tool", error: "no grounding" }] });

    await tools.get("oracle.guide-factory-batch")!.handler({ tool_names: ["tool-advisor", "totally-fake-tool"] });

    expect(mockCallTool).toHaveBeenCalledWith("oracle.guide-factory-batch", {
      tool_names: ["tool-advisor", "totally-fake-tool"],
    });
  });
});

describe("oracle.guide-factory-approve", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards id as POST /tools/oracle.guide-factory-approve", async () => {
    const { tools, mockCallTool } = setupGuideFactory();
    mockCallTool.mockResolvedValue({ id: "tool-advisor-1", status: "approved" });

    await tools.get("oracle.guide-factory-approve")!.handler({ id: "tool-advisor-1" });

    expect(mockCallTool).toHaveBeenCalledWith("oracle.guide-factory-approve", { id: "tool-advisor-1" });
  });

  it("propagates lint-failed conflict as isError", async () => {
    const { tools, mockCallTool } = setupGuideFactory();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "guidefactory: cannot approve a draft that failed lint" }],
    });

    const result = await tools.get("oracle.guide-factory-approve")!.handler({ id: "broken-1" });

    expect(result.isError).toBe(true);
  });
});

describe("oracle.guide-factory-reject", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards id + reason as POST /tools/oracle.guide-factory-reject", async () => {
    const { tools, mockCallTool } = setupGuideFactory();
    mockCallTool.mockResolvedValue({ id: "tool-advisor-1", status: "rejected" });

    await tools.get("oracle.guide-factory-reject")!.handler({ id: "tool-advisor-1", reason: "conteudo incorreto" });

    expect(mockCallTool).toHaveBeenCalledWith("oracle.guide-factory-reject", {
      id: "tool-advisor-1",
      reason: "conteudo incorreto",
    });
  });
});

describe("oracle.guide-factory-list", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards status filter as GET /tools/oracle.guide-factory-list", async () => {
    const { tools, mockCallToolGet } = setupGuideFactory();
    mockCallToolGet.mockResolvedValue({ items: [{ id: "tool-advisor-1", status: "approved" }] });

    await tools.get("oracle.guide-factory-list")!.handler({ status: "approved" });

    expect(mockCallToolGet).toHaveBeenCalledWith("oracle.guide-factory-list", { status: "approved" });
  });

  it("defaults to no explicit status when omitted (server applies pending_review)", async () => {
    const { tools, mockCallToolGet } = setupGuideFactory();
    mockCallToolGet.mockResolvedValue({ items: [] });

    await tools.get("oracle.guide-factory-list")!.handler({});

    expect(mockCallToolGet).toHaveBeenCalledWith("oracle.guide-factory-list", {});
  });
});

