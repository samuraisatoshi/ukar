/**
 * Tests for registerOracleDigestTools (CD-ORACLE-DIGEST-GENERATOR).
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { registerOracleDigestTools, RAG_ORACLE_DIGEST_TOOL_COUNT } from "./rag_oracle_digest.js";
import type { CoreClient } from "../coreClient.js";

type ToolEntry = {
  name: string;
  handler: (input: Record<string, unknown>) => Promise<CallToolResult>;
};

function setupOracleDigest(): {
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

  registerOracleDigestTools(server, client);
  return { tools, mockCallTool };
}

describe("total tool count", () => {
  it("RAG_ORACLE_DIGEST_TOOL_COUNT is 2", () => {
    expect(RAG_ORACLE_DIGEST_TOOL_COUNT).toBe(2);
  });

  it("registerOracleDigestTools registers exactly 2 tools", () => {
    const { tools } = setupOracleDigest();
    expect(tools.size).toBe(2);
    expect(tools.has("oracle.digest-generate")).toBe(true);
    expect(tools.has("oracle.digest-backfill")).toBe(true);
  });
});

describe("oracle.digest-backfill", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards guide_slugs as POST /tools/oracle.digest-backfill", async () => {
    const { tools, mockCallTool } = setupOracleDigest();
    mockCallTool.mockResolvedValue({
      processed: 2,
      results: [{ guide_slug: "antagonist-gate", digest_guide_path: "docs/oracle-guides/antagonist-gate-digest.md", sections_processed: 5 }],
      errors: [],
    });

    await tools.get("oracle.digest-backfill")!.handler({ guide_slugs: ["antagonist-gate", "skillforge-candidates"] });

    expect(mockCallTool).toHaveBeenCalledWith("oracle.digest-backfill", {
      guide_slugs: ["antagonist-gate", "skillforge-candidates"],
    });
  });
});

describe("oracle.digest-generate", () => {
  beforeEach(() => vi.resetAllMocks());

  it("forwards guide_slug + section_slug as POST /tools/oracle.digest-generate", async () => {
    const { tools, mockCallTool } = setupOracleDigest();
    mockCallTool.mockResolvedValue({
      digest: "Resumo denso.",
      guide_slug: "antagonist-gate",
      section_slug: "antagonist-gate",
    });

    const result = await tools.get("oracle.digest-generate")!.handler({
      guide_slug: "antagonist-gate",
      section_slug: "antagonist-gate",
    });

    expect(mockCallTool).toHaveBeenCalledWith("oracle.digest-generate", {
      guide_slug: "antagonist-gate",
      section_slug: "antagonist-gate",
    });
    expect(result.isError).toBeFalsy();
    expect(JSON.parse((result.content[0] as { text: string }).text)).toMatchObject({
      digest: "Resumo denso.",
    });
  });

  it("propagates callTool error as isError (e.g. unknown guide)", async () => {
    const { tools, mockCallTool } = setupOracleDigest();
    mockCallTool.mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "oracle.digest-generate: guide not found: does-not-exist" }],
    });

    const result = await tools.get("oracle.digest-generate")!.handler({
      guide_slug: "does-not-exist",
      section_slug: "overview",
    });

    expect(result.isError).toBe(true);
  });
});
