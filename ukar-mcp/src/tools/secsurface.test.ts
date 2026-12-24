// Tests of security.surface-check: registration, schema, forward, error pass-through and the STE lint of its texts.
// CD-SECSURF-EVALUATOR.

import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, expect, it, vi } from "vitest";
import { z } from "zod";
import type { CoreClient } from "../coreClient.js";
import { lint } from "../ste/lint.js";
import { SECSURFACE_TOOL_COUNT, registerSecSurfaceTools } from "./secsurface.js";

type Handler = (input: Record<string, unknown>) => Promise<CallToolResult>;
interface Config {
  description?: string;
  inputSchema?: Record<string, z.ZodType>;
}

function setup(result: unknown): { name: string; config: Config; handler: Handler; callTool: ReturnType<typeof vi.fn> } {
  const callTool = vi.fn().mockResolvedValue(result);
  const tools: { name: string; config: Config; handler: Handler }[] = [];
  const fake = { registerTool: (name: string, config: Config, handler: Handler) => tools.push({ name, config, handler }) };
  registerSecSurfaceTools(fake as unknown as McpServer, { callTool } as unknown as CoreClient);
  const first = tools[0];
  if (first === undefined || tools.length !== SECSURFACE_TOOL_COUNT) throw new Error("security.surface-check was not registered once");
  return { ...first, callTool };
}

describe("security.surface-check", () => {
  it("registers one tool whose model name is security_surface-check", () => {
    const t = setup({});
    expect(t.name).toBe("security.surface-check");
    expect(t.name.replace(".", "_")).toBe("security_surface-check");
  });

  it("requires workspace_id and sha", () => {
    const schema = z.object(setup({}).config.inputSchema ?? {});
    expect(schema.safeParse({ workspace_id: "WS", sha: "abc" }).success).toBe(true);
    expect(schema.safeParse({ workspace_id: "WS" }).success).toBe(false);
    expect(schema.safeParse({ sha: "abc" }).success).toBe(false);
  });

  it("forwards to the core route and returns the summary and the ref", async () => {
    const out = { key: "WS@abc#x", ref: "ref:secsurf-report:WS@abc#x", summary: { fail: 1, clean: false } };
    const t = setup(out);
    const r = await t.handler({ workspace_id: "WS", sha: "abc" });
    expect(t.callTool).toHaveBeenCalledWith("security.surface-check", { workspace_id: "WS", sha: "abc" });
    const text = (r.content[0] as { text: string }).text;
    expect(JSON.parse(text)).toEqual(out);
    expect(r.isError).toBeUndefined();
  });

  it("passes a core error through as an MCP error", async () => {
    const err = { isError: true, content: [{ type: "text", text: "commit is not in the local repository" }] };
    const r = await setup(err).handler({ workspace_id: "WS", sha: "x" });
    expect(r.isError).toBe(true);
  });

  it("has a description in ASD-STE100", () => {
    const report = lint(setup({}).config.description ?? "");
    const broken = report.violations.map((v) => `${report.sentences[v.index]?.text ?? ""} [${v.reason}]`);
    expect(broken).toEqual([]);
  });
});
