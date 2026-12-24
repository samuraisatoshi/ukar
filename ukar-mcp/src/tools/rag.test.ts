/**
 * Tests for registerRagTools and total tool count (35 domain-map + 4 rag = 39).
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { registerRagTools, RAG_TOOL_COUNT } from "./rag.js";
import { registerDomainMapTools, DOMAINMAP_TOOL_COUNT } from "./domainmap.js";
import type { CoreClient } from "../coreClient.js";

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

type ToolEntry = {
  name: string;
  handler: (input: Record<string, unknown>) => Promise<CallToolResult>;
};

function setupRag(): {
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

  registerRagTools(server, client);
  return { tools, mockCallTool };
}

function setupAll(): { tools: Map<string, ToolEntry> } {
  const mockCallTool = vi.fn();
  const client = { callTool: mockCallTool, health: vi.fn() } as unknown as CoreClient;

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

  registerDomainMapTools(server, client);
  registerRagTools(server, client);
  return { tools };
}

// ---------------------------------------------------------------------------
// Tool count
// ---------------------------------------------------------------------------

describe("total tool count", () => {
  it("RAG_TOOL_COUNT is 5", () => {
    expect(RAG_TOOL_COUNT).toBe(5);
  });

  it("DOMAINMAP_TOOL_COUNT + RAG_TOOL_COUNT = 42", () => {
    expect(DOMAINMAP_TOOL_COUNT + RAG_TOOL_COUNT).toBe(42);
  });

  it("registerRagTools registers exactly 5 tools", () => {
    const { tools } = setupRag();
    expect(tools.size).toBe(5);
    expect(tools.has("rag.index")).toBe(true);
    expect(tools.has("rag.search")).toBe(true);
    expect(tools.has("rag.vault-search")).toBe(true);
    expect(tools.has("rag.vault-reindex")).toBe(true);
    expect(tools.has("rag.vault-reindex-status")).toBe(true);
  });

  it("all tools combined = 42", () => {
    const { tools } = setupAll();
    expect(tools.size).toBe(42);
  });

});

// ---------------------------------------------------------------------------
// rag.index forwarding
// ---------------------------------------------------------------------------

describe("rag.index", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards documents array to callTool", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({ indexed: 2 });

    const docs = [
      { id: "d1", text: "hello world" },
      { id: "d2", text: "foo bar", source: "file.go" },
    ];
    await tools.get("rag.index")!.handler({ documents: docs });

    expect(mockCallTool).toHaveBeenCalledWith("rag.index", { documents: docs });
  });

  it("returns JSON text content on success", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({ indexed: 1 });

    const result = await tools
      .get("rag.index")!
      .handler({ documents: [{ id: "d1", text: "hi" }] });

    expect(result.isError).toBeFalsy();
    expect(result.content[0]).toMatchObject({ type: "text" });
  });

  it("propagates callTool error as isError", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "server error (HTTP 500)" }],
    });

    const result = await tools
      .get("rag.index")!
      .handler({ documents: [{ id: "d1", text: "hi" }] });

    expect(result.isError).toBe(true);
  });
});

// ---------------------------------------------------------------------------
// rag.search forwarding
// ---------------------------------------------------------------------------

describe("rag.search", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards query and k to callTool", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({ results: [] });

    await tools.get("rag.search")!.handler({ query: "find handlers", k: 5 });

    expect(mockCallTool).toHaveBeenCalledWith("rag.search", {
      query: "find handlers",
      k: 5,
    });
  });

  it("forwards query without k (optional)", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({ results: [] });

    await tools.get("rag.search")!.handler({ query: "functions" });

    expect(mockCallTool).toHaveBeenCalledWith("rag.search", {
      query: "functions",
    });
  });

  it("returns JSON text on success", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({ results: [{ chunk: { id: "c1" } }] });

    const result = await tools.get("rag.search")!.handler({ query: "q" });

    expect(result.isError).toBeFalsy();
    expect(result.content[0]).toMatchObject({ type: "text" });
});

  it("forwards query, k, and doc_class to callTool (CT-CHUNKER-2)", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({ results: [] });

    await tools
      .get("rag.search")!
      .handler({ query: "find handlers", k: 5, doc_class: "kb" });

    expect(mockCallTool).toHaveBeenCalledWith("rag.search", {
      query: "find handlers",
      k: 5,
      doc_class: "kb",
    });
  });
});

// ---------------------------------------------------------------------------
// rag.vault-search forwarding (CT-CHUNKER-2)
// ---------------------------------------------------------------------------

describe("rag.vault-search", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards query and top_k to callTool", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({ results: [], workspace_id: "WS" });

    await tools.get("rag.vault-search")!.handler({ query: "onboarding", top_k: 5 });

    expect(mockCallTool).toHaveBeenCalledWith("rag.vault-search", {
      query: "onboarding",
      top_k: 5,
    });
  });

  it("forwards query and doc_class (omitting top_k)", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({ results: [], workspace_id: "WS" });

    await tools.get("rag.vault-search")!.handler({ query: "onboarding", doc_class: "kb" });

    expect(mockCallTool).toHaveBeenCalledWith("rag.vault-search", {
      query: "onboarding",
      doc_class: "kb",
    });
  });

  it("returns JSON text on success", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({ results: [{ chunk: { id: "v1" } }] });

    const result = await tools.get("rag.vault-search")!.handler({ query: "q" });

    expect(result.isError).toBeFalsy();
    expect(result.content[0]).toMatchObject({ type: "text" });
  });

  it("propagates callTool error as isError", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "server error (HTTP 500)" }],
    });

    const result = await tools.get("rag.vault-search")!.handler({ query: "q" });

    expect(result.isError).toBe(true);
  });
});

// ---------------------------------------------------------------------------
// rag.vault-reindex-status forwarding (CT-REIDXOBS-1)
// ---------------------------------------------------------------------------

describe("rag.vault-reindex-status", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards job_id to callTool", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({ job_id: "reindex-1", status: "running", indexed: 0 });

    await tools.get("rag.vault-reindex-status")!.handler({ job_id: "reindex-1" });

    expect(mockCallTool).toHaveBeenCalledWith("rag.vault-reindex-status", {
      job_id: "reindex-1",
    });
  });

  it("returns JSON text on success (done)", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({ job_id: "reindex-1", status: "done", indexed: 42 });

    const result = await tools
      .get("rag.vault-reindex-status")!
      .handler({ job_id: "reindex-1" });

    expect(result.isError).toBeFalsy();
    expect(result.content[0]).toMatchObject({ type: "text" });
  });

  it("returns JSON text on success (failed, with error field)", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({
      job_id: "reindex-1",
      status: "failed",
      indexed: 0,
      error: "exit status 1",
    });

    const result = await tools
      .get("rag.vault-reindex-status")!
      .handler({ job_id: "reindex-1" });

    expect(result.isError).toBeFalsy();
    const text = (result.content[0] as { text: string }).text;
    expect(text).toContain("failed");
  });

  it("propagates a 404-style error (unknown job_id) as isError", async () => {
    const { tools, mockCallTool } = setupRag();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "job not found" }],
    });

    const result = await tools
      .get("rag.vault-reindex-status")!
      .handler({ job_id: "missing" });

    expect(result.isError).toBe(true);
  });
});