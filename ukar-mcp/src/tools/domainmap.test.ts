/**
 * Tests for registerDomainMapTools.
 *
 * Strategy:
 *   - Spy on McpServer.registerTool to capture (name, config, handler) triples
 *     without connecting the server to a transport.
 *   - Wrap each captured handler so the raw test input is parsed against the
 *     tool's OWN inputSchema (z.object(shape).parse(input)) before invoking
 *     it — mirroring what the real MCP SDK does (validate + strip unknown
 *     keys). Without this, a forwarding test can't tell whether a field is
 *     actually declared in inputSchema: the raw object would reach the
 *     handler unchanged regardless (round-4 review Major #1 — proved by
 *     mutation: reverting a schema fix left the whole suite green until this
 *     wrapper was added).
 *   - Use a fake CoreClient (mockCallTool) to verify forwarding.
 *   - Spot-check a representative sample of tools; assert total = 31.

 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { z } from "zod";
import {
  registerDomainMapTools,
  DOMAINMAP_TOOL_COUNT,
} from "./domainmap.js";
import type { CoreClient } from "../coreClient.js";

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

type ToolEntry = {
  name: string;
  handler: (input: Record<string, unknown>) => Promise<CallToolResult>;
};

/**
 * Creates a McpServer spy that captures registerTool calls, and a fake
 * CoreClient whose callTool is a vi.fn(). Returns {tools, mockCallTool}.
 */
function setup(): { tools: Map<string, ToolEntry>; mockCallTool: ReturnType<typeof vi.fn> } {
  const mockCallTool = vi.fn();
  const client = {
    callTool: mockCallTool,
    health: vi.fn().mockResolvedValue(true),
  } as unknown as CoreClient;

  const tools = new Map<string, ToolEntry>();
  const server = new McpServer({ name: "test", version: "0.0.0" });
  vi.spyOn(server, "registerTool").mockImplementation(
    (name: string, config: unknown, handler: unknown) => {
      const rawHandler = handler as (input: Record<string, unknown>) => Promise<CallToolResult>;
      const shape = (config as { inputSchema?: z.ZodRawShape }).inputSchema;
      const wrappedHandler = shape
        ? (input: Record<string, unknown>) => rawHandler(z.object(shape).parse(input))
        : rawHandler;
      tools.set(name, { name, handler: wrappedHandler });
      return {} as ReturnType<typeof server.registerTool>;
    },
  );

  registerDomainMapTools(server, client);
  return { tools, mockCallTool };
}

// ---------------------------------------------------------------------------
// 32-tool count
// ---------------------------------------------------------------------------

describe("registerDomainMapTools — registration count", () => {
  it("registers exactly 37 tools", () => {
    const { tools } = setup();
    expect(tools.size).toBe(37);
    expect(DOMAINMAP_TOOL_COUNT).toBe(37);
  });

  it("includes all expected tool names", () => {

    const { tools } = setup();
    const expected = [
      "domainmap.analyze",
      "domainmap.entity-list",
      "domainmap.where-is",
      "domainmap.query",
      "domainmap.impact",
      "domainmap.dependents",
      "domainmap.view",
      "domainmap.implementors",
      "domainmap.cross-impact",
      "domainmap.conformance-check",
      "domainmap.gate-check",
      "domainmap.snapshot",
      "domainmap.baseline-report",
      "domainmap.card-context",
      "domainmap.context-brief",
      "domainmap.federate",
      "domainmap.contract-register",
      "domainmap.contract-list",
      "domainmap.views",
      "domainmap.view-get",
      "domainmap.entity-enrich",
      "domainmap.reset",
      "domainmap.rag-index",
      "domainmap.rag-index-status",
      "domainmap.rag-search",
      "domainmap.generate-ignore-file",
      "domainmap.roots-add",
      "domainmap.roots-list",
      "domainmap.roots-remove",
      "domainmap.analyze-all",
      "domainmap.analyze-all-async",
      "domainmap.analyze-all-status",
      "domainmap.view-export",
      "domainmap.prune-orphan-scopes",
      "domainmap.purge-ghost-vectors",
    ];
    for (const name of expected) {
      expect(tools.has(name), `tool ${name} should be registered`).toBe(true);
    }
  });
});

// ---------------------------------------------------------------------------
// Forwarding — sample tools
// ---------------------------------------------------------------------------

describe("domainmap.analyze forwarding", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards workspace_id + root + mode to callTool", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ id: "snap-1", entity_count: 5 });

    const handler = tools.get("domainmap.analyze")!.handler;
    const result = await handler({ workspace_id: "ws", root: "/src", mode: "syntax" });

    expect(mockCallTool).toHaveBeenCalledWith("domainmap.analyze", {
      workspace_id: "ws",
      root: "/src",
      mode: "syntax",
    });
    expect(result.content[0]).toMatchObject({ type: "text" });
    expect(result.isError).toBeFalsy();
  });

  it("propagates callTool error as isError result", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "server error (HTTP 500)" }],
    });

    const handler = tools.get("domainmap.analyze")!.handler;
    const result = await handler({ workspace_id: "ws", root: "/src" });

    expect(result.isError).toBe(true);
    expect(result.content[0]).toMatchObject({ type: "text", text: expect.stringContaining("500") });
  });
});

describe("domainmap.prune-orphan-scopes forwarding (CD-DOMAINMAP-ORPHAN-SCOPE-GC)", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards only workspace_id when apply is omitted (preview is the server default)", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ applied: false, layers: [] });

    await tools.get("domainmap.prune-orphan-scopes")!.handler({ workspace_id: "ws" });

    expect(mockCallTool).toHaveBeenCalledWith("domainmap.prune-orphan-scopes", { workspace_id: "ws" });
  });

  it("forwards apply=true", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ applied: true, layers: [] });

    await tools.get("domainmap.prune-orphan-scopes")!.handler({ workspace_id: "ws", apply: true });

    expect(mockCallTool).toHaveBeenCalledWith("domainmap.prune-orphan-scopes", {
      workspace_id: "ws",
      apply: true,
    });
  });

  it("rejects a non-boolean apply before reaching the core", async () => {
    const { tools, mockCallTool } = setup();
    // The test wrapper parses the input against the tool's own schema first, like the MCP SDK does.
    expect(() =>
      tools.get("domainmap.prune-orphan-scopes")!.handler({ workspace_id: "ws", apply: "yes" }),
    ).toThrow();

    expect(mockCallTool).not.toHaveBeenCalled();
  });

  it("surfaces a conflict answer as an error result", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "client error (HTTP 409)" }],
    });

    const result = await tools.get("domainmap.prune-orphan-scopes")!.handler({ workspace_id: "ws", apply: true });

    expect(result.isError).toBe(true);
  });
});

describe("domainmap.query forwarding", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards workspace_id + query + k", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ results: [] });

    await tools.get("domainmap.query")!.handler({
      workspace_id: "ws",
      query: "handler",
      k: 5,
    });

    expect(mockCallTool).toHaveBeenCalledWith("domainmap.query", {
      workspace_id: "ws",
      query: "handler",
      k: 5,
    });
  });
});

describe("domainmap.implementors — 409 error propagation", () => {
  beforeEach(() => vi.resetAllMocks());

  it("propagates 409 ErrTypeCheckRequired as McpToolError", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "conflict (HTTP 409): type-check extraction required" }],
    });

    const result = await tools.get("domainmap.implementors")!.handler({
      workspace_id: "ws",
      interface_fqn: "pkg.Repo",
    });

    expect(result.isError).toBe(true);
    expect(result.content[0]).toMatchObject({ type: "text" });
  });

  it("forwards workspace_id and interface_fqn", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue([]);

    await tools.get("domainmap.implementors")!.handler({
      workspace_id: "ws",
      interface_fqn: "pkg.IFace",
    });

    expect(mockCallTool).toHaveBeenCalledWith("domainmap.implementors", {
      workspace_id: "ws",
      interface_fqn: "pkg.IFace",
    });
  });
});

describe("domainmap.federate — 501 forwarding", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards and returns the 501 error from core as isError", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "not supported by this ukar-core installation" }],
    });

    const result = await tools.get("domainmap.federate")!.handler({
      workspace_id: "ws",
    });

    expect(result.isError).toBe(true);
    expect(result.content[0]).toMatchObject({
      type: "text",
      text: "not supported by this ukar-core installation",
    });
  });
});

describe("domainmap.reset forwarding (CD-DOMAINMAP-RESET-SCOPED)", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards only workspace_id for a full reset", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ reset: true });

    await tools.get("domainmap.reset")!.handler({ workspace_id: "ws-reset" });

    expect(mockCallTool).toHaveBeenCalledWith("domainmap.reset", {
      workspace_id: "ws-reset",
    });
  });

  it("forwards every selector field (zod would strip any field missing from the schema)", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ applied: false, layers: [] });
    const input = {
      workspace_id: "ws",
      root_name: "api",
      language: "go",
      mode: "syntax",
      apply: true,
    };

    await tools.get("domainmap.reset")!.handler(input);

    expect(mockCallTool).toHaveBeenCalledWith("domainmap.reset", input);
  });

  it("forwards a root path selector", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ applied: false, layers: [] });

    await tools.get("domainmap.reset")!.handler({ workspace_id: "ws", root: "/repo/api" });

    expect(mockCallTool).toHaveBeenCalledWith("domainmap.reset", {
      workspace_id: "ws",
      root: "/repo/api",
    });
  });

  it("rejects a non-boolean apply before reaching the core", () => {
    const { tools, mockCallTool } = setup();

    expect(() =>
      tools.get("domainmap.reset")!.handler({ workspace_id: "ws", root_name: "api", apply: "yes" }),
    ).toThrow();

    expect(mockCallTool).not.toHaveBeenCalled();
  });
});

describe("domainmap.purge-ghost-vectors forwarding (CD-DOMAINMAP-RESET-SCOPED)", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards only workspace_id when apply is omitted (preview is the server default)", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ applied: false, total: 0 });

    await tools.get("domainmap.purge-ghost-vectors")!.handler({ workspace_id: "ws" });

    expect(mockCallTool).toHaveBeenCalledWith("domainmap.purge-ghost-vectors", { workspace_id: "ws" });
  });

  it("forwards apply=true", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ applied: true, total: 3 });

    await tools.get("domainmap.purge-ghost-vectors")!.handler({ workspace_id: "ws", apply: true });

    expect(mockCallTool).toHaveBeenCalledWith("domainmap.purge-ghost-vectors", {
      workspace_id: "ws",
      apply: true,
    });
  });

  it("rejects a non-boolean apply before reaching the core", () => {
    const { tools, mockCallTool } = setup();

    expect(() =>
      tools.get("domainmap.purge-ghost-vectors")!.handler({ workspace_id: "ws", apply: "yes" }),
    ).toThrow();

    expect(mockCallTool).not.toHaveBeenCalled();
  });

  it("surfaces an unknown workspace as an error result", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "client error (HTTP 404)" }],
    });

    const result = await tools.get("domainmap.purge-ghost-vectors")!.handler({ workspace_id: "nope" });

    expect(result.isError).toBe(true);
  });
});

describe("domainmap.cross-impact forwarding", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards fqn_a, fqn_b, and optional kinds", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ impacted: ["pkg.C"] });

    await tools.get("domainmap.cross-impact")!.handler({
      workspace_id: "ws",
      fqn_a: "pkg.A",
      fqn_b: "pkg.B",
      kinds: ["calls"],
      max_depth: 3,
    });

    expect(mockCallTool).toHaveBeenCalledWith("domainmap.cross-impact", {
      workspace_id: "ws",
      fqn_a: "pkg.A",
      fqn_b: "pkg.B",
      kinds: ["calls"],
      max_depth: 3,
    });
  });
});

// ---------------------------------------------------------------------------
// root_name/language forwarding — regression tests for round-3 review's
// Critical finding: entity-enrich and analyze-async lacked root_name (zod
// silently strips unknown fields, so the Go-side parity fix was inert for
// these 2 of the 3 callers via the actual MCP client).
// ---------------------------------------------------------------------------

describe("domainmap.entity-enrich forwarding", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards root_name and language (not just root)", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ id: "snap-1" });

    const handler = tools.get("domainmap.entity-enrich")!.handler;
    await handler({ workspace_id: "ws", root_name: "backend-go", language: "go" });

    expect(mockCallTool).toHaveBeenCalledWith("domainmap.entity-enrich", {
      workspace_id: "ws",
      root_name: "backend-go",
      language: "go",
    });
  });

  it("does not require root (wsDir default, same as domainmap.analyze)", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ id: "snap-1" });

    const handler = tools.get("domainmap.entity-enrich")!.handler;
    await handler({ workspace_id: "ws" });

    expect(mockCallTool).toHaveBeenCalledWith("domainmap.entity-enrich", {
      workspace_id: "ws",
    });
  });
});

describe("domainmap.analyze-async forwarding", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards root_name (not just root)", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ workspace_id: "ws", job_id: "job-1", status: "started" });

    const handler = tools.get("domainmap.analyze-async")!.handler;
    await handler({ workspace_id: "ws", root_name: "backend-go" });

    expect(mockCallTool).toHaveBeenCalledWith("domainmap.analyze-async", {
      workspace_id: "ws",
      root_name: "backend-go",
    });
  });
});

// ---------------------------------------------------------------------------
// isMcpToolError integration: toResult helper
// ---------------------------------------------------------------------------

describe("toResult helper (via handler)", () => {
  it("wraps successful result as text content", async () => {
    const { tools, mockCallTool } = setup();
    const payload = { total_entities: 10 };
    mockCallTool.mockResolvedValue(payload);

    const result = await tools.get("domainmap.context-brief")!.handler({ workspace_id: "ws" });

    expect(result.isError).toBeFalsy();
    expect(result.content).toHaveLength(1);
    expect(result.content[0]).toMatchObject({ type: "text" });
    expect((result.content[0] as { type: "text"; text: string }).text).toBe(
      JSON.stringify(payload),
    );
  });
});
