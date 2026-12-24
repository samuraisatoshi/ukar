/**
 * Tests for registerRagOracleTools, including oracle.consult (CT-CONSULT-3).
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { registerRagOracleTools, RAG_ORACLE_TOOL_COUNT } from "./rag_oracle.js";
import type { CoreClient } from "../coreClient.js";

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

type ToolEntry = {
  name: string;
  handler: (input: Record<string, unknown>) => Promise<CallToolResult>;
};

function setupRagOracle(): {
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

  registerRagOracleTools(server, client);
  return { tools, mockCallTool, mockCallToolGet };
}

// ---------------------------------------------------------------------------
// Tool count
// ---------------------------------------------------------------------------

describe("total tool count", () => {
  it("RAG_ORACLE_TOOL_COUNT is 11", () => {
    expect(RAG_ORACLE_TOOL_COUNT).toBe(11);
  });

  it("registerRagOracleTools registers exactly 11 tools", () => {
    const { tools } = setupRagOracle();
    expect(tools.size).toBe(11);
    expect(tools.has("rag.oracle-search")).toBe(true);
    expect(tools.has("oracle.search-tools")).toBe(true);
    expect(tools.has("rag.oracle-index")).toBe(true);
    expect(tools.has("oracle.reindex")).toBe(true);
    expect(tools.has("oracle.reindex-status")).toBe(true);
    expect(tools.has("oracle.coverage-audit")).toBe(true);
    expect(tools.has("oracle.gaps-report")).toBe(true);
    expect(tools.has("oracle.consult")).toBe(true);
    expect(tools.has("oracle.stale-report")).toBe(true);
    expect(tools.has("oracle.stale-resolve")).toBe(true);
    expect(tools.has("oracle.tool-error-report")).toBe(true);
    expect(tools.has("oracle.stale-mark")).toBe(false);
  });
});

describe("oracle.search-tools", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards query/detail/limit as POST /tools/oracle.search-tools", async () => {
    const { tools, mockCallTool } = setupRagOracle();
    mockCallTool.mockResolvedValue({
      tools: [{ name: "cardtask_move", description: "Transitions a cardtask through its FSM." }],
    });

    const result = await tools.get("oracle.search-tools")!.handler({
      query: "block cardtask move with antagonist review",
      detail: "name_description",
      limit: 5,
    });

    expect(mockCallTool).toHaveBeenCalledWith("oracle.search-tools", {
      query: "block cardtask move with antagonist review",
      detail: "name_description",
      limit: 5,
    });
    expect(result.isError).toBeFalsy();
    expect(JSON.parse((result.content[0] as { text: string }).text)).toMatchObject({
      tools: [{ name: "cardtask_move" }],
    });
  });
});

describe("oracle.tool-error-report", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards with no params and returns the report verbatim", async () => {
    const { tools, mockCallTool } = setupRagOracle();
    mockCallTool.mockResolvedValue({
      total_errors: 2,
      groups: [{ tool_name: "agent.receive", status_code: 500, count: 2 }],
    });

    const result = await tools.get("oracle.tool-error-report")!.handler({});

    expect(mockCallTool).toHaveBeenCalledWith("oracle.tool-error-report", {});
    expect(result.isError).toBeFalsy();
    expect(JSON.parse((result.content[0] as { text: string }).text)).toMatchObject({
      total_errors: 2,
    });
  });
});


// ---------------------------------------------------------------------------
// oracle.consult forwarding (CT-CONSULT-3)
// ---------------------------------------------------------------------------

describe("oracle.consult", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards intent to callTool as POST /tools/oracle.consult", async () => {
    const { tools, mockCallTool } = setupRagOracle();
    mockCallTool.mockResolvedValue({ covered: false, misses_registrado: true, sugestao: "fallback humano" });

    await tools.get("oracle.consult")!.handler({ intent: "como acompanhar o reindex do vault" });

    expect(mockCallTool).toHaveBeenCalledWith("oracle.consult", {
      intent: "como acompanhar o reindex do vault",
    });
  });

  it("forwards intent + workspace_id together", async () => {
    const { tools, mockCallTool } = setupRagOracle();
    mockCallTool.mockResolvedValue({ covered: true });

    await tools.get("oracle.consult")!.handler({
      intent: "meu card não move para doing",
      workspace_id: "ws1",
    });

    expect(mockCallTool).toHaveBeenCalledWith("oracle.consult", {
      intent: "meu card não move para doing",
      workspace_id: "ws1",
    });
  });

  it("returns JSON text content on success (covered fixture)", async () => {
    const { tools, mockCallTool } = setupRagOracle();
    mockCallTool.mockResolvedValue({
      covered: true,
      proxima_acao: { tool: "rag_vault-reindex-status" },
      fontes: ["oracle:vault-reindex-guide#overview"],
    });

    const result = await tools
      .get("oracle.consult")!
      .handler({ intent: "como acompanhar o reindex do vault" });

    expect(result.isError).toBeFalsy();
    expect(result.content[0]).toMatchObject({ type: "text" });
    expect(JSON.parse((result.content[0] as { text: string }).text)).toMatchObject({
      covered: true,
      proxima_acao: { tool: "rag_vault-reindex-status" },
    });
  });

  it("returns the honest not-covered shape verbatim", async () => {
    const { tools, mockCallTool } = setupRagOracle();
    mockCallTool.mockResolvedValue({
      covered: false,
      misses_registrado: true,
      sugestao: "fallback humano",
    });

    const result = await tools
      .get("oracle.consult")!
      .handler({ intent: "pergunta completamente desconhecida" });

    expect(result.isError).toBeFalsy();
    expect(JSON.parse((result.content[0] as { text: string }).text)).toEqual({
      covered: false,
      misses_registrado: true,
      sugestao: "fallback humano",
    });
  });

  it("propagates callTool error as isError", async () => {
    const { tools, mockCallTool } = setupRagOracle();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "server error (HTTP 500)" }],
    });

    const result = await tools
      .get("oracle.consult")!
      .handler({ intent: "qualquer coisa" });

    expect(result.isError).toBe(true);
  });
});

// ---------------------------------------------------------------------------
// oracle.stale-report / oracle.stale-resolve forwarding (EP-106 Wave 4)
// ---------------------------------------------------------------------------

describe("oracle.stale-report", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards with no params and returns the report verbatim", async () => {
    const { tools, mockCallToolGet } = setupRagOracle();
    mockCallToolGet.mockResolvedValue({
      entries: [{ tool_name: "tool.x", guide_doc_ids: ["guide-a"], last_commit_sha: "sha1", last_commit_files: ["a.go"], marked_at: "2026-01-01T00:00:00Z" }],
      total_needs_review: 1,
    });

    const result = await tools.get("oracle.stale-report")!.handler({});

    expect(mockCallToolGet).toHaveBeenCalledWith("oracle.stale-report", {});
    expect(result.isError).toBeFalsy();
    expect(JSON.parse((result.content[0] as { text: string }).text)).toMatchObject({
      total_needs_review: 1,
    });
  });
});

describe("oracle.stale-resolve", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards tool_name to callTool", async () => {
    const { tools, mockCallTool } = setupRagOracle();
    mockCallTool.mockResolvedValue({ ok: true });

    await tools.get("oracle.stale-resolve")!.handler({ tool_name: "tool.x" });

    expect(mockCallTool).toHaveBeenCalledWith("oracle.stale-resolve", { tool_name: "tool.x" });
  });

  it("propagates callTool error as isError", async () => {
    const { tools, mockCallTool } = setupRagOracle();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "server error (HTTP 500)" }],
    });

    const result = await tools.get("oracle.stale-resolve")!.handler({ tool_name: "tool.x" });

    expect(result.isError).toBe(true);
  });
});
