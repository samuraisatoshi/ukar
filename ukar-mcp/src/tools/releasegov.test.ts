// Tests for releasegov and gated GitHub MCP tools (CD-RELGOV-02, CD-RELGOV-03).

import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, expect, it, vi } from "vitest";
import { z } from "zod";
import type { CoreClient } from "../coreClient.js";
import { lint } from "../ste/lint.js";
import { RELEASEGOV_TOOL_COUNT, registerReleaseGovTools } from "./releasegov.js";

interface ToolRec {
  name: string;
  config: { description?: string; inputSchema?: Record<string, z.ZodType> };
  handler: (input: Record<string, unknown>) => Promise<CallToolResult>;
}

function setup(result: unknown): { tools: Map<string, ToolRec>; callTool: ReturnType<typeof vi.fn> } {
  const callTool = vi.fn().mockResolvedValue(result);
  const tools = new Map<string, ToolRec>();
  const fake = {
    registerTool: (name: string, config: ToolRec["config"], handler: ToolRec["handler"]) => {
      tools.set(name, { name, config, handler });
    },
  };
  registerReleaseGovTools(fake as unknown as McpServer, { callTool } as unknown as CoreClient);
  if (tools.size !== RELEASEGOV_TOOL_COUNT) throw new Error(`expected ${RELEASEGOV_TOOL_COUNT} releasegov tools`);
  return { tools, callTool };
}

describe("releasegov tools", () => {
  it("registers all six releasegov and GitHub tools", () => {
    const { tools } = setup({});
    expect([...tools.keys()]).toEqual([
      "release.preflight",
      "release.policy-check",
      "release.push",
      "github.pr-create",
      "github.pr-merge",
      "github.repo-harden",
    ]);
  });

  it("validates required inputs and forwards calls", async () => {
    const out = { ok: true, receipt_hash: "abc" };
    const { tools, callTool } = setup(out);

    const push = tools.get("release.push")!;
    expect(z.object(push.config.inputSchema ?? {}).safeParse({ workspace_id: "ukar" }).success).toBe(true);
    expect(z.object(push.config.inputSchema ?? {}).safeParse({}).success).toBe(false);
    await push.handler({ workspace_id: "ukar", dry_run: true });
    expect(callTool).toHaveBeenCalledWith("release.push", { workspace_id: "ukar", dry_run: true });

    const prMerge = tools.get("github.pr-merge")!;
    expect(z.object(prMerge.config.inputSchema ?? {}).safeParse({ workspace_id: "ukar", number: 0 }).success).toBe(false);
    expect(z.object(prMerge.config.inputSchema ?? {}).safeParse({ workspace_id: "ukar", number: 5 }).success).toBe(true);

    const harden = tools.get("github.repo-harden")!;
    await harden.handler({ workspace_id: "ukar", mode: "audit" });
    expect(callTool).toHaveBeenCalledWith("github.repo-harden", { workspace_id: "ukar", mode: "audit" });
  });

  it("has ASD-STE100 compliant descriptions", () => {
    const { tools } = setup({});
    for (const [name, t] of tools) {
      const report = lint(t.config.description ?? "");
      const broken = report.violations.map((v) => `${name}: ${report.sentences[v.index]?.text ?? ""} [${v.reason}]`);
      expect(broken).toEqual([]);
    }
  });
});
