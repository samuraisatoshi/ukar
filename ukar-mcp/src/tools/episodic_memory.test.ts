import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, expect, it, vi } from "vitest";
import { z } from "zod";
import type { CoreClient } from "../coreClient.js";
import { classify, normalizeToolName } from "../policy/classes.js";
import { PROFILE_TOOL_COUNTS, registerProfile, type Profile } from "../profiles.js";
import { lint } from "../ste/lint.js";
import { EPISODIC_MEMORY_TOOL_COUNT, registerEpisodicMemoryTools } from "./episodic_memory.js";

type Handler = (input: Record<string, unknown>) => Promise<CallToolResult>;

interface Registered {
  name: string;
  config: { description?: string; inputSchema?: Record<string, z.ZodType> };
  handler: Handler;
}

function setup() {
  const callTool = vi.fn();
  const tools: Registered[] = [];
  const fake = {
    registerTool: (name: string, config: Registered["config"], handler: Handler) => {
      tools.push({ name, config, handler });
    },
  };
  registerEpisodicMemoryTools(fake as unknown as McpServer, { callTool } as unknown as CoreClient);
  return { tools, callTool };
}

function namesOf(profile: Profile): string[] {
  const names: string[] = [];
  const fake = { registerTool: (name: string) => void names.push(name) };
  registerProfile(fake as unknown as McpServer, {} as CoreClient, profile);
  return names;
}

describe("episodic memory tools", () => {
  it("registers both tools in the workspace profile only", () => {
    const { tools } = setup();
    expect(EPISODIC_MEMORY_TOOL_COUNT).toBe(2);
    expect(tools).toHaveLength(EPISODIC_MEMORY_TOOL_COUNT);
    expect(tools.map((t) => normalizeToolName(t.name))).toEqual([
      "episodic_precheck",
      "episodic_quarantine-review",
    ]);
    const workspace = namesOf("workspace");
    expect(workspace).toContain("episodic.precheck");
    expect(workspace).toContain("episodic.quarantine-review");
    expect(PROFILE_TOOL_COUNTS.workspace).toBeGreaterThanOrEqual(EPISODIC_MEMORY_TOOL_COUNT);
    for (const p of ["code", "infra", "data", "all", "kanban", "system", "security", "core"] as const) {
      expect(namesOf(p)).not.toContain("episodic.precheck");
      expect(namesOf(p)).not.toContain("episodic.quarantine-review");
    }
  });

  it("classifies budgets explicitly", () => {
    expect(classify("episodic.precheck")).toBe("get");
    expect(classify("episodic.quarantine-review")).toBe("exec");
  });

  it("forwards inputs cleanly", async () => {
    const { tools, callTool } = setup();
    callTool.mockResolvedValue({ enabled: true, verdict: "ALLOW" });
    await tools[0]!.handler({ workspace_id: "ukar", topic: "wal-replay", action: "verify" });
    await tools[1]!.handler({ workspace_id: "ukar", op: "promote", claim_id: 7 });
    expect(callTool.mock.calls).toEqual([
      ["episodic.precheck", { workspace_id: "ukar", topic: "wal-replay", action: "verify" }],
      ["episodic.quarantine-review", { workspace_id: "ukar", op: "promote", claim_id: 7 }],
    ]);
  });

  it("passes ASD-STE100 lint on all descriptions", () => {
    const { tools } = setup();
    for (const t of tools) {
      for (const text of [
        t.config.description ?? "",
        ...Object.values(t.config.inputSchema ?? {}).map((v) => v.description ?? ""),
      ]) {
        const report = lint(text);
        const broken = report.violations.map((v) => `${report.sentences[v.index]?.text ?? ""} [${v.reason}]`);
        expect(broken, `${t.name}: ${text}`).toEqual([]);
      }
    }
  });
});
