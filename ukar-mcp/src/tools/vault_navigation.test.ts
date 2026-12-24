/**
 * Tests for registerVaultNavigationTools and total tool count.
 * Covers vault.inspect, vault.manage, vault.compress-folder (pre-existing),
 * the CT-COMPRESS-3 async surface (vault.compress-async, -async-status,
 * -apply), and the CT-DEDUP-3/CT-DEDUPFIX-2 async surface (vault.dedup-async,
 * -status, -apply, -cancel).
 */


import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, it, expect, vi, beforeEach } from "vitest";
import {
  registerVaultNavigationTools,
  VAULT_NAVIGATION_TOOL_COUNT,
} from "./vault_navigation.js";
import type { CoreClient } from "../coreClient.js";

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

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

  registerVaultNavigationTools(server, client);
  return { tools, mockCallTool };
}

// ---------------------------------------------------------------------------
// Tool count
// ---------------------------------------------------------------------------

describe("total tool count", () => {
  it("VAULT_NAVIGATION_TOOL_COUNT is 10", () => {
    expect(VAULT_NAVIGATION_TOOL_COUNT).toBe(10);
  });

  it("registerVaultNavigationTools registers exactly 10 tools", () => {
    const { tools } = setup();
    expect(tools.size).toBe(10);
    expect(tools.has("vault.inspect")).toBe(true);
    expect(tools.has("vault.manage")).toBe(true);
    expect(tools.has("vault.compress-folder")).toBe(true);
    expect(tools.has("vault.compress-async")).toBe(true);
    expect(tools.has("vault.compress-async-status")).toBe(true);
    expect(tools.has("vault.compress-apply")).toBe(true);
    expect(tools.has("vault.dedup-async")).toBe(true);
    expect(tools.has("vault.dedup-status")).toBe(true);
    expect(tools.has("vault.dedup-apply")).toBe(true);
    expect(tools.has("vault.dedup-cancel")).toBe(true);
  });
});

// ---------------------------------------------------------------------------
// vault.compress-async forwarding
// ---------------------------------------------------------------------------

describe("vault.compress-async", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards folder to callTool", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      job_id: "job-1",
      folder: "12-Scope-Docs",
      status: "running",
      docs: [],
    });

    await tools.get("vault.compress-async")!.handler({ folder: "12-Scope-Docs" });

    expect(mockCallTool).toHaveBeenCalledWith("vault.compress-async", {
      folder: "12-Scope-Docs",
    });
  });

  it("returns JSON text on success", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ job_id: "job-1", folder: "KB", status: "running", docs: [] });

    const result = await tools
      .get("vault.compress-async")!
      .handler({ folder: "KB" });

    expect(result.isError).toBeFalsy();
    expect(result.content[0]).toMatchObject({ type: "text" });
  });

  it("propagates callTool error as isError", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "folder is required" }],
    });

    const result = await tools.get("vault.compress-async")!.handler({ folder: "" });

    expect(result.isError).toBe(true);
  });
});

// ---------------------------------------------------------------------------
// vault.compress-async-status forwarding
// ---------------------------------------------------------------------------

describe("vault.compress-async-status", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards job_id to callTool", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ job_id: "job-1", folder: "KB", status: "done", docs: [] });

    await tools.get("vault.compress-async-status")!.handler({ job_id: "job-1" });

    expect(mockCallTool).toHaveBeenCalledWith("vault.compress-async-status", {
      job_id: "job-1",
    });
  });

  it("forwards folder to callTool (alternative lookup key)", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ job_id: "job-1", folder: "KB", status: "done", docs: [] });

    await tools.get("vault.compress-async-status")!.handler({ folder: "KB" });

    expect(mockCallTool).toHaveBeenCalledWith("vault.compress-async-status", {
      folder: "KB",
    });
  });

  it("returns the full proposal shape (docs/items/evidence) as JSON text", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      job_id: "job-1",
      folder: "KB",
      status: "done",
      docs: [
        {
          path: "KB/entry.md",
          card_id: "CD-1",
          status: "proposed",
          items: [
            {
              heading: "Old Section",
              start_line: 10,
              end_line: 20,
              reason: "stale",
              text: "...",
              evidence: { card_id: "CD-1", overlap_score: 0.9 },
            },
          ],
        },
      ],
    });

    const result = await tools
      .get("vault.compress-async-status")!
      .handler({ job_id: "job-1" });

    expect(result.isError).toBeFalsy();
    const text = (result.content[0] as { text: string }).text;
    expect(text).toContain("evidence");
    expect(text).toContain("overlap_score");
  });

  it("propagates a 404-style error as isError", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "vault_compress job not found" }],
    });

    const result = await tools
      .get("vault.compress-async-status")!
      .handler({ job_id: "missing" });

    expect(result.isError).toBe(true);
  });
});

// ---------------------------------------------------------------------------
// vault.compress-apply forwarding
// ---------------------------------------------------------------------------

describe("vault.compress-apply", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards job_id and confirm=true to callTool", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ job_id: "job-1", docs: [] });

    await tools
      .get("vault.compress-apply")!
      .handler({ job_id: "job-1", confirm: true });

    expect(mockCallTool).toHaveBeenCalledWith("vault.compress-apply", {
      job_id: "job-1",
      confirm: true,
    });
  });

  it("forwards confirm=false as-is (server enforces the 422 gate, not the client)", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "confirm must be true to apply a vault_compress proposal" }],
    });

    const result = await tools
      .get("vault.compress-apply")!
      .handler({ job_id: "job-1", confirm: false });

    expect(mockCallTool).toHaveBeenCalledWith("vault.compress-apply", {
      job_id: "job-1",
      confirm: false,
    });
    expect(result.isError).toBe(true);
  });

  it("returns JSON text with per-doc apply results on success", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      job_id: "job-1",
      docs: [{ path: "KB/entry.md", applied: true, items_applied: 1 }],
    });

    const result = await tools
      .get("vault.compress-apply")!
      .handler({ job_id: "job-1", confirm: true });

    expect(result.isError).toBeFalsy();
    expect(result.content[0]).toMatchObject({ type: "text" });
  });

  it("propagates a 409-style error (job not done) as isError", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "vault_compress job is not done" }],
    });

    const result = await tools
      .get("vault.compress-apply")!
      .handler({ job_id: "job-1", confirm: true });

    expect(result.isError).toBe(true);
  });
});

// ---------------------------------------------------------------------------
// vault.dedup-async forwarding
// ---------------------------------------------------------------------------

describe("vault.dedup-async", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards workspace_id to callTool", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      workspace_id: "WS",
      job_id: "job-1",
      status: "started",
    });

    await tools.get("vault.dedup-async")!.handler({ workspace_id: "WS" });

    expect(mockCallTool).toHaveBeenCalledWith("vault.dedup-async", {
      workspace_id: "WS",
    });
  });

  it("returns JSON text on success", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ workspace_id: "WS", job_id: "job-1", status: "started" });

    const result = await tools.get("vault.dedup-async")!.handler({ workspace_id: "WS" });

    expect(result.isError).toBeFalsy();
    expect(result.content[0]).toMatchObject({ type: "text" });
  });

it("propagates callTool error as isError", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "workspace_id is required" }],
    });

    const result = await tools.get("vault.dedup-async")!.handler({ workspace_id: "" });

    expect(result.isError).toBe(true);
  });

  it("forwards judge_concurrency to callTool when provided", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ workspace_id: "WS", job_id: "job-1", status: "started" });

    await tools.get("vault.dedup-async")!.handler({ workspace_id: "WS", judge_concurrency: 5 });

    expect(mockCallTool).toHaveBeenCalledWith("vault.dedup-async", {
      workspace_id: "WS",
      judge_concurrency: 5,
    });
  });
});

// ---------------------------------------------------------------------------
// vault.dedup-status forwarding
// ---------------------------------------------------------------------------

describe("vault.dedup-status", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards job_id to callTool", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      job_id: "job-1",
      workspace_id: "WS",
      status: "done",
      progress: { chunks_scanned: 10, docs_scanned: 3 },
      proposals: [],
      started_at: "2026-08-15T00:00:00Z",
    });

    await tools.get("vault.dedup-status")!.handler({ job_id: "job-1" });

    expect(mockCallTool).toHaveBeenCalledWith("vault.dedup-status", {
      job_id: "job-1",
    });
  });

  it("forwards workspace_id to callTool (alternative lookup key)", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      job_id: "job-1",
      workspace_id: "WS",
      status: "done",
      progress: { chunks_scanned: 10, docs_scanned: 3 },
      proposals: [],
      started_at: "2026-08-15T00:00:00Z",
    });

    await tools.get("vault.dedup-status")!.handler({ workspace_id: "WS" });

    expect(mockCallTool).toHaveBeenCalledWith("vault.dedup-status", {
      workspace_id: "WS",
    });
  });

  it("returns the proposal shape (pairs with evidence) as JSON text", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      job_id: "job-1",
      workspace_id: "WS",
      status: "done",
      progress: { chunks_scanned: 10, docs_scanned: 3 },
      proposals: [
        {
          doc_a: "KB/entry-a.md",
          doc_b: "KB/entry-b.md",
          source_a: "KB/entry-a.md",
          source_b: "KB/entry-b.md",
          score_embedding: 0.92,
          secoes_coincidentes: [],
          acao_sugerida: "drop",
          rationale: "near-duplicate",
          needs_judgment: false,
        },
      ],
      started_at: "2026-08-15T00:00:00Z",
    });

    const result = await tools.get("vault.dedup-status")!.handler({ job_id: "job-1" });

    expect(result.isError).toBeFalsy();
    const text = (result.content[0] as { text: string }).text;
    expect(text).toContain("acao_sugerida");
    expect(text).toContain("score_embedding");
  });

  it("propagates a 404-style error as isError", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "job not found" }],
    });

    const result = await tools.get("vault.dedup-status")!.handler({ job_id: "missing" });

    expect(result.isError).toBe(true);
  });
});

// ---------------------------------------------------------------------------
// vault.dedup-apply forwarding
// ---------------------------------------------------------------------------

describe("vault.dedup-apply", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards job_id and confirm=true to callTool", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({ job_id: "job-1", applied: 1, skipped: 0, results: [] });

    await tools.get("vault.dedup-apply")!.handler({ job_id: "job-1", confirm: true });

    expect(mockCallTool).toHaveBeenCalledWith("vault.dedup-apply", {
      job_id: "job-1",
      confirm: true,
    });
  });

  it("forwards confirm=false as-is (server enforces the 422 gate, not the client)", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "confirm must be true to apply" }],
    });

    const result = await tools
      .get("vault.dedup-apply")!
      .handler({ job_id: "job-1", confirm: false });

    expect(mockCallTool).toHaveBeenCalledWith("vault.dedup-apply", {
      job_id: "job-1",
      confirm: false,
    });
    expect(result.isError).toBe(true);
  });

  it("returns JSON text with per-pair apply results on success", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      job_id: "job-1",
      applied: 1,
      skipped: 0,
      results: [{ doc_a: "KB/a.md", doc_b: "KB/b.md", action: "drop", status: "applied" }],
    });

    const result = await tools
      .get("vault.dedup-apply")!
      .handler({ job_id: "job-1", confirm: true });

    expect(result.isError).toBeFalsy();
    expect(result.content[0]).toMatchObject({ type: "text" });
  });

  it("propagates a 404-style error (unknown job_id) as isError", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "job not found" }],
    });

    const result = await tools
      .get("vault.dedup-apply")!
      .handler({ job_id: "missing", confirm: true });

    expect(result.isError).toBe(true);
  });
});

// ---------------------------------------------------------------------------
// vault.dedup-cancel forwarding
// ---------------------------------------------------------------------------

describe("vault.dedup-cancel", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards job_id to callTool", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      job_id: "job-1",
      workspace_id: "WS",
      status: "cancelled",
      progress: { chunks_scanned: 7, docs_scanned: 3 },
      proposals: [],
      started_at: "2026-08-15T00:00:00Z",
    });

    await tools.get("vault.dedup-cancel")!.handler({ job_id: "job-1" });

    expect(mockCallTool).toHaveBeenCalledWith("vault.dedup-cancel", {
      job_id: "job-1",
    });
  });

  it("returns JSON text with the cancelled status and preserved progress/proposals", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      job_id: "job-1",
      workspace_id: "WS",
      status: "cancelled",
      progress: { chunks_scanned: 10, docs_scanned: 4 },
      proposals: [{ doc_a: "KB/a.md", doc_b: "KB/b.md", needs_judgment: true }],
      started_at: "2026-08-15T00:00:00Z",
    });

    const result = await tools.get("vault.dedup-cancel")!.handler({ job_id: "job-1" });

    expect(result.isError).toBeFalsy();
    const text = (result.content[0] as { text: string }).text;
    expect(text).toContain("cancelled");
    expect(text).toContain("chunks_scanned");
  });

  it("propagates a 404-style error (unknown job_id) as isError", async () => {
    const { tools, mockCallTool } = setup();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "job not found" }],
    });

    const result = await tools.get("vault.dedup-cancel")!.handler({ job_id: "missing" });

    expect(result.isError).toBe(true);
  });
});
