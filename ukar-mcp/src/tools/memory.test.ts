// Tests of memory.audit and memory.index-rebuild: registration, schema, call body, error pass-through and the STE lint of their texts.
// CD-MEMORY-MCP-TOOL-D1.

import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, expect, it, vi } from "vitest";
import { z } from "zod";
import type { CoreClient } from "../coreClient.js";
import { classify, normalizeToolName } from "../policy/classes.js";
import { PROFILE_TOOL_COUNTS, registerProfile, type Profile } from "../profiles.js";
import { lint } from "../ste/lint.js";
import { MEMORY_TOOL_COUNT, registerMemoryTools } from "./memory.js";

type Handler = (input: Record<string, unknown>) => Promise<CallToolResult>;

interface Config {
  description?: string;
  inputSchema?: Record<string, z.ZodType>;
}

interface Registered {
  name: string;
  config: Config;
  handler: Handler;
}

function setup(): { tools: Registered[]; callTool: ReturnType<typeof vi.fn> } {
  const callTool = vi.fn();
  const tools: Registered[] = [];
  const fake = {
    registerTool: (name: string, config: Config, handler: Handler) => {
      tools.push({ name, config, handler });
    },
  };
  registerMemoryTools(fake as unknown as McpServer, { callTool } as unknown as CoreClient);
  return { tools, callTool };
}

function named(tools: Registered[], name: string): Registered {
  const found = tools.find((t) => t.name === name);
  if (found === undefined) throw new Error(`${name} was not registered`);
  return found;
}

function schemaOf(tool: Registered): z.ZodObject<Record<string, z.ZodType>> {
  if (tool.config.inputSchema === undefined) throw new Error(`${tool.name} has no input schema`);
  return z.object(tool.config.inputSchema);
}

function namesOf(profile: Profile): string[] {
  const names: string[] = [];
  const fake = { registerTool: (name: string) => void names.push(name) };
  registerProfile(fake as unknown as McpServer, {} as CoreClient, profile);
  return names;
}

const TOOLS = ["memory.audit", "memory.index-rebuild"] as const;

const AUDIT_ANSWER = {
  current: { exists: true, version: "abc", chars: 9000, tokens: 2250, lines: 80 },
  coverage: { missing: ["feedback-a.md"], missing_total: 1, missing_shown: 1, broken: [], broken_total: 0, broken_shown: 0 },
  proposed: { entries: 81, lines: 90, chars: 8000, tokens: 2000, overruns: [] },
  retrieval: { current_top3: 0.8, proposed_top3: 0.97, checked: 81, skipped: 0, current_missing: 1 },
};

describe("memory tools registration", () => {
  it("registers memory.audit and memory.index-rebuild, that the model sees as memory_audit and memory_index-rebuild", () => {
    const { tools } = setup();
    expect(MEMORY_TOOL_COUNT).toBe(2);
    expect(tools.length).toBe(MEMORY_TOOL_COUNT); // the constant of the profile sum is the number that the function registers
    expect(tools.map((t) => t.name)).toEqual([...TOOLS]);
    expect(tools.map((t) => normalizeToolName(t.name))).toEqual(["memory_audit", "memory_index-rebuild"]);
  });

  it("runs them in the ukar-workspace profile only", () => {
    const workspace = namesOf("workspace");
    for (const t of TOOLS) expect(workspace, t).toContain(t);
    expect(PROFILE_TOOL_COUNTS.workspace).toBeGreaterThanOrEqual(MEMORY_TOOL_COUNT); // the sum of the profile has the term
    expect(new Set(workspace).size).toBe(workspace.length);
    for (const p of ["code", "infra", "data", "all", "kanban", "system", "security"] as const) {
      for (const t of TOOLS) expect(namesOf(p), `${t} in ${p}`).not.toContain(t);
    }
  });

  it("runs them in the 1500 token class of the budget", () => {
    for (const t of TOOLS) expect(classify(t), t).toBe("exec");
  });
});

describe("memory tools input schema", () => {
  const { tools } = setup();
  const audit = schemaOf(named(tools, "memory.audit"));
  const rebuild = schemaOf(named(tools, "memory.index-rebuild"));

  it("memory.audit takes verify only", () => {
    expect(Object.keys(audit.shape)).toEqual(["verify"]);
    expect(audit.safeParse({}).success).toBe(true);
    expect(audit.safeParse({ verify: true }).success).toBe(true);
    expect(audit.safeParse({ verify: "yes" }).success).toBe(false);
  });

  it("memory.index-rebuild takes confirm, min_top3 and max_drop only", () => {
    expect(Object.keys(rebuild.shape).sort()).toEqual(["confirm", "max_drop", "min_top3"]);
    expect(rebuild.safeParse({}).success).toBe(true);
    expect(rebuild.safeParse({ confirm: true, min_top3: 0.8, max_drop: 0.1 }).success).toBe(true);
  });

  it.each([
    ["confirm that is not a boolean", { confirm: "true" }],
    ["min_top3 above 1", { min_top3: 1.5 }],
    ["min_top3 below 0", { min_top3: -0.1 }],
    ["max_drop above 1", { max_drop: 2 }],
    ["max_drop below 0", { max_drop: -0.5 }],
    ["min_top3 that is not a number", { min_top3: "high" }],
  ])("rejects %s", (_label, input) => {
    expect(rebuild.safeParse(input).success).toBe(false);
  });

  it("has no input that names a path, a folder, a file or a workspace", () => {
    for (const tool of tools) {
      const keys = Object.keys(schemaOf(tool).shape);
      expect(keys.filter((k) => /path|dir|folder|file|root|workspace|archive/i.test(k)), tool.name).toEqual([]);
    }
  });
});

describe("memory tools call body", () => {
  it.each([
    [{}, {}],
    [{ verify: true }, { verify: true }],
    [{ verify: false }, { verify: false }],
    [{ verify: undefined }, {}],
  ])("memory.audit with %j posts %j", async (input, body) => {
    const { tools, callTool } = setup();
    callTool.mockResolvedValue(AUDIT_ANSWER);
    await named(tools, "memory.audit").handler(input);
    expect(callTool).toHaveBeenCalledTimes(1);
    expect(callTool).toHaveBeenCalledWith("memory.audit", body);
  });

  it.each([
    [{}, {}],
    [{ confirm: true }, { confirm: true }],
    [{ confirm: false }, { confirm: false }],
    [{ confirm: true, min_top3: 0.8, max_drop: 0.1 }, { confirm: true, min_top3: 0.8, max_drop: 0.1 }],
    [{ confirm: undefined, min_top3: 0.8, max_drop: undefined }, { min_top3: 0.8 }],
  ])("memory.index-rebuild with %j posts %j", async (input, body) => {
    const { tools, callTool } = setup();
    callTool.mockResolvedValue({ mode: "dry_run" });
    await named(tools, "memory.index-rebuild").handler(input);
    expect(callTool).toHaveBeenCalledTimes(1);
    expect(callTool).toHaveBeenCalledWith("memory.index-rebuild", body);
  });

  it("never sends a path, even when the caller gives one", async () => {
    const { tools, callTool } = setup();
    callTool.mockResolvedValue({});
    await named(tools, "memory.audit").handler({ verify: true, path: "/etc", memory_dir: "/x", workspace: "OTHER" });
    await named(tools, "memory.index-rebuild").handler({ confirm: true, archive_dir: "/x", path: "/etc" });
    expect(callTool.mock.calls).toEqual([
      ["memory.audit", { verify: true }],
      ["memory.index-rebuild", { confirm: true }],
    ]);
  });

  it("returns the answer of the core as JSON text", async () => {
    const { tools, callTool } = setup();
    callTool.mockResolvedValue(AUDIT_ANSWER);
    const result = await named(tools, "memory.audit").handler({ verify: true });
    expect(result.isError).toBeFalsy();
    expect(JSON.parse((result.content[0] as { text: string }).text)).toEqual(AUDIT_ANSWER);
  });
});

describe("memory tools errors", () => {
  it.each([
    ["a bad share", "request error (HTTP 400): memoryindex: invalid value: min_top3 and max_drop are shares between 0 and 1"],
    ["a folder that leaves the projects folder", "request error (HTTP 403): memoryindex: outside the projects folder: the memory folder leads to /x, outside /y"],
    ["an Ollama that is not local", "request error (HTTP 403): memoryindex: not a local server: no text is sent"],
    ["a workspace with no memory folder", 'request error (HTTP 404): memoryindex: memory folder of workspace "WS" (root /r): memoryindex: no memory folder: /h/.claude/projects/-r/memory does not exist'],
    ["a refused rebuild", "memoryindex: refused: the retrieval of the proposed index is 83%, the minimum is 90%"],
    ["a changed index", "memoryindex: replace the index: memoryindex: the index changed after the plan: the index on disk has version a and the plan used b"],
    ["an embedding model that fails", "server error (HTTP 502): the local embedding model failed or did not answer; check that Ollama runs and that the embedding model is installed"],
  ])("returns %s as an error result, unchanged", async (_label, text) => {
    for (const name of TOOLS) {
      const { tools, callTool } = setup();
      callTool.mockResolvedValue({ isError: true, content: [{ type: "text", text }] });
      const result = await named(tools, name).handler({});
      expect(result.isError, name).toBe(true);
      expect(result.content, name).toEqual([{ type: "text", text }]);
    }
  });

  it("gives the 404 for a workspace with no memory folder with its context: the workspace, the root and the folder", async () => {
    const { tools, callTool } = setup();
    const text = 'request error (HTTP 404): memoryindex: memory folder of workspace "WS" (root /r): memoryindex: no memory folder: /h/.claude/projects/-r/memory does not exist';
    callTool.mockResolvedValue({ isError: true, content: [{ type: "text", text }] });
    const result = await named(tools, "memory.audit").handler({});
    const message = (result.content[0] as { text: string }).text;
    for (const part of ["HTTP 404", 'workspace "WS"', "root /r", "/memory"]) expect(message).toContain(part);
  });
});

describe("memory tools texts", () => {
  const { tools } = setup();
  const texts: [string, string][] = tools.flatMap((t) => [
    [`${t.name} description`, t.config.description ?? ""] as [string, string],
    ...Object.entries(t.config.inputSchema ?? {}).map(([k, v]): [string, string] => [`${t.name} ${k}`, v.description ?? ""]),
  ]);

  it.each(texts)("%s is not empty and follows the STE rule", (_where, text) => {
    expect(text).not.toBe("");
    const report = lint(text);
    const broken = report.violations.map((v) => `${report.sentences[v.index]?.text ?? ""} [${v.reason}]`);
    expect(broken).toEqual([]);
  });

  it("the description of memory.audit says that it changes no file, takes no path and returns no memory text", () => {
    const d = (named(tools, "memory.audit").config.description ?? "").toLowerCase();
    for (const phrase of ["changes no file", "give no path", "never the text of a memory", "verify true", "local embedding model", "hook length", "the runway", "fall under 40 characters", "no line points to"]) {
      expect(d, phrase).toContain(phrase);
    }
  });

  it("the description of memory.index-rebuild says that a write needs confirm true and that it keeps a backup", () => {
    const d = (named(tools, "memory.index-rebuild").config.description ?? "").toLowerCase();
    for (const phrase of ["dry run", "a write needs confirm true", "backup", "min_top3", "changed after the plan", "give no path", "local embedding model", "plain lines", "as long as the size limit allows", "archive or merge memories"]) {
      expect(d, phrase).toContain(phrase);
    }
  });
});
