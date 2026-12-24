// Manifest contract: every registered tool has a class and a budget in tool-budgets.json.
// Regenerate the file with UPDATE_TOOL_BUDGETS=1 npx vitest run src/policy/classes.test.ts

import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { describe, expect, it } from "vitest";
import type { CoreClient } from "../coreClient.js";
import { registerProfile, type Profile } from "../profiles.js";
import {
  CLASS_BUDGETS, FILE_WRITE_RECEIPT_TOOLS, OVERRIDES, RAW_TOOLS, RECEIPT_TOOLS, buildManifest, classify, classifyOrUndefined,
  normalizeToolName,
  supportsIfHash,
} from "./classes.js";

const PROFILES: Profile[] = ["code", "infra", "data", "all", "kanban", "workspace", "system", "security", "core"];
const MANIFEST_PATH = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "tool-budgets.json");

function registeredNames(): string[] {
  const names: string[] = [];
  const fake = { registerTool: (name: string) => void names.push(name) };
  for (const p of PROFILES) registerProfile(fake as unknown as McpServer, {} as CoreClient, p);
  return [...new Set(names)];
}

describe("tool classes and the manifest", () => {
  const names = registeredNames();

  it("enumerates the tools of every profile", () => {
    expect(names.length).toBeGreaterThan(500);
    expect(names).toContain("ref.read");
  });

  it("fails on any tool that matches no rule and has no override", () => {
    const missing = names.filter((n) => classifyOrUndefined(n) === undefined);
    expect(missing.map((n) => `unclassified tool: ${normalizeToolName(n)}`)).toEqual([]);
  });

  it("tool-budgets.json lists every tool with its class and budget", () => {
    const manifest = buildManifest(names);
    if (process.env.UPDATE_TOOL_BUDGETS === "1") {
      writeFileSync(MANIFEST_PATH, `${JSON.stringify(manifest, null, 2)}\n`);
    }
    const disk = JSON.parse(readFileSync(MANIFEST_PATH, "utf8")) as { tools: Record<string, unknown> };
    const missing = Object.keys(manifest.tools).filter((t) => disk.tools[t] === undefined);
    expect(missing.map((t) => `tool missing from tool-budgets.json: ${t}`)).toEqual([]);
    expect(disk).toEqual(JSON.parse(JSON.stringify(manifest)));
  });

  it("buildManifest throws with the tool name when a tool is unclassified", () => {
    expect(() => buildManifest(["zzz.qqq"])).toThrow("unclassified tool: zzz_qqq");
  });

  it("every override names a registered tool", () => {
    const normalized = new Set(names.map(normalizeToolName));
    const stale = Object.keys(OVERRIDES).filter((o) => !normalized.has(o));
    expect(stale).toEqual([]);
  });

  it("classifies the hot tools as the contract says", () => {
    expect(classify("cardtask.move")).toBe("mutation");
    expect(classify("cardtask.validate")).toBe("mutation");
    expect(classify("file.edit-lines")).toBe("mutation");
    expect(classify("file.read")).toBe("read");
    expect(classify("file.search")).toBe("search");
    expect(classify("rag.oracle-search")).toBe("search");
    expect(classify("kanban.card-get")).toBe("get");
    expect(classify("kanban.sprint-list")).toBe("list");
    expect(classify("mcp__ukar-kanban__context_note-add")).toBe("mutation");
  });

  it("a mutation verb alone gives other; only the allowlist is mutation; raw tools are raw", () => {
    const names = new Set(registeredNames().map(normalizeToolName));
    expect(RECEIPT_TOOLS.size).toBe(22);
    expect(FILE_WRITE_RECEIPT_TOOLS.size).toBe(9);
    const lists = [...RECEIPT_TOOLS, ...FILE_WRITE_RECEIPT_TOOLS];
    expect(lists.filter((t) => !names.has(t)).map((t) => `receipt list names an unregistered tool: ${t}`)).toEqual([]);
    for (const t of lists) expect(classify(t), t).toBe("mutation");
    for (const t of RAW_TOOLS) expect(classify(t), t).toBe("raw");
    expect(classify("handoff.generate")).toBe("raw");
    expect(classify("pty.session-write")).toBe("raw");
    expect(CLASS_BUDGETS.raw.uncapped).toBe(true);
    const listed = new Set(lists);
    const verbMutations = [...names].filter((n) => !listed.has(n) && classify(n) === "mutation");
    expect(verbMutations).toEqual([]);
  });

  it("reads the verb from the end of the name", () => {
    expect(classify("deploy.manifest-add-env-var")).toBe("other");
    expect(classify("rag.vault-reindex-status")).toBe("get");
    expect(classify("kanban.card-depends-on-remove")).toBe("other");
    expect(classify("kanban.card-create")).toBe("other");
    expect(classify("domainmap.analyze-all-async")).toBe("exec");
  });

  it("normalizes names and knows the if_hash tools", () => {
    expect(normalizeToolName("mcp__ukar-code__file_read")).toBe("file_read");
    expect(normalizeToolName("file.read-section")).toBe("file_read-section");
    expect(supportsIfHash("file.read")).toBe(true);
    expect(supportsIfHash("file.search")).toBe(false);
    expect(CLASS_BUDGETS.mutation.tokens).toBe(60);
  });
});
