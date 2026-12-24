import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { describe, expect, it } from "vitest";
import { z } from "zod";
import { type CoreClient } from "../coreClient.js";
import { type Profile, PROFILE_TOOL_COUNTS, registerProfile } from "../profiles.js";
import {
  ALL_PROFILES,
  buildCatalog,
  type McpCatalog,
  serializeCatalog,
  simulateDispatch,
  type ToolDef,
} from "./exporter.js";

function canonicalize(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(canonicalize);
  if (v !== null && typeof v === "object") {
    const out: Record<string, unknown> = {};
    for (const k of Object.keys(v as Record<string, unknown>).sort()) {
      const child = (v as Record<string, unknown>)[k];
      if (child !== undefined) out[k] = canonicalize(child);
    }
    return out;
  }
  return v;
}

function sampleFromSchema(schema: unknown): unknown {
  if (!schema || typeof schema !== "object") return undefined;
  const def = (schema as { _zod?: { def?: Record<string, unknown> } })._zod?.def;
  if (!def) return undefined;
  switch (def.type) {
    case "optional":
    case "nullable":
    case "default":
    case "prefault":
      return sampleFromSchema(def.innerType);
    case "string": {
      const s = schema as z.ZodType;
      if (Array.isArray(def.checks) && def.checks.length > 0 && !s.safeParse("sample").success) {
        return "ref:art:abc123";
      }
      return "sample";
    }
    case "number":
    case "int":
      return 1;
    case "boolean":
      return true;
    case "enum": {
      const entries = def.entries as Record<string, unknown> | undefined;
      const values = def.values as unknown[] | undefined;
      return entries ? Object.values(entries)[0] : values?.[0] ?? "a";
    }
    case "literal": {
      const values = def.values as unknown[] | undefined;
      return values?.[0] ?? def.value;
    }
    case "array":
      return [sampleFromSchema(def.element) ?? "x"];
    case "record":
      return { k: "v" };
    case "object": {
      const out: Record<string, unknown> = {};
      const shape = (def.shape ?? {}) as Record<string, unknown>;
      for (const [k, v] of Object.entries(shape)) out[k] = sampleFromSchema(v);
      return out;
    }
    case "union": {
      const opts = (def.options ?? []) as unknown[];
      return sampleFromSchema(opts[0]);
    }
    default:
      return "x";
  }
}

function lookupTool(catalog: McpCatalog, profile: Profile, name: string): ToolDef {
  const def = catalog.profile_overrides[profile]?.[name] ?? catalog.tools[name];
  if (!def) throw new Error(`Missing tool ${name} for profile ${profile}`);
  return def;
}

describe("MCP catalog exporter (CD-MCP-01)", () => {
  const catalog = buildCatalog();

  it("exports all nine profiles with unique tools and valid object schemas", () => {
    expect(Object.keys(catalog.profiles).sort()).toEqual([...ALL_PROFILES].sort());
    for (const p of ALL_PROFILES) {
      const list = catalog.profiles[p] ?? [];
      expect(list.length, `profile ${p} non-empty`).toBeGreaterThan(0);
      expect(new Set(list).size, `profile ${p} unique`).toBe(list.length);
      for (const name of list) {
        const def = lookupTool(catalog, p, name);
        expect(def.input_schema.type, `${p}:${name} schema`).toBe("object");
      }
    }
    // Profiles verified by server.test.ts must match PROFILE_TOOL_COUNTS exactly.
    for (const p of ["code", "infra", "data", "security", "core", "all"] as Profile[]) {
      expect(catalog.profiles[p]?.length, `profile ${p}`).toBe(PROFILE_TOOL_COUNTS[p]);
    }
  });

  it("keeps core lean forwarder schemas separate from domain profile schemas", () => {
    const coreFileRead = lookupTool(catalog, "core", "file.read");
    const codeFileRead = lookupTool(catalog, "code", "file.read");
    expect(coreFileRead.dispatch.kind).toBe("unwrap_args");
    expect(codeFileRead.dispatch.kind).toBe("post");
    expect(Object.keys((coreFileRead.input_schema.properties ?? {}) as Record<string, unknown>).sort()).toEqual([
      "args",
      "workspace_id",
    ]);
    expect(Object.keys((codeFileRead.input_schema.properties ?? {}) as Record<string, unknown>)).not.toEqual([
      "args",
      "workspace_id",
    ]);
  });

  it("matches every live TS tool handler call across all nine profiles", async () => {
    for (const p of ALL_PROFILES) {
      let lastCall: { method: "GET" | "POST"; endpoint: string; headers: Record<string, string>; body: Record<string, unknown> } | null = null;
      const spy = {
        callTool: async (endpoint: string, body: unknown) => {
          lastCall = { method: "POST", endpoint, headers: {}, body: (body ?? {}) as Record<string, unknown> };
          return { ok: true };
        },
        callToolGet: async (endpoint: string, params: Record<string, string> = {}) => {
          lastCall = { method: "GET", endpoint, headers: {}, body: params };
          return { ok: true };
        },
        callToolWithHeaders: async (endpoint: string, body: unknown, headers: Record<string, string> = {}) => {
          lastCall = { method: "POST", endpoint, headers, body: (body ?? {}) as Record<string, unknown> };
          return { ok: true };
        },
      } as unknown as CoreClient;

      const recorded: Array<{ name: string; inputSchema: unknown; handler: (input: Record<string, unknown>) => Promise<unknown> }> = [];
      const fakeServer = {
        registerTool: (name: string, cfg: { inputSchema?: unknown }, handler: (input: Record<string, unknown>) => Promise<unknown>) => {
          recorded.push({ name, inputSchema: cfg.inputSchema, handler });
        },
      } as unknown as McpServer;

      registerProfile(fakeServer, spy, p);

      for (const tool of recorded) {
        const schema = !tool.inputSchema
          ? z.object({})
          : "_zod" in (tool.inputSchema as Record<string, unknown>)
            ? (tool.inputSchema as z.ZodType)
            : z.object(tool.inputSchema as z.ZodRawShape);
        const input = (sampleFromSchema(schema) ?? {}) as Record<string, unknown>;
        const def = lookupTool(catalog, p, tool.name);

        lastCall = null;
        await tool.handler(input);
        expect(lastCall, `${p}:${tool.name} called client`).not.toBeNull();
        const expected = simulateDispatch(def.dispatch, input);
        expect(canonicalize(lastCall), `${p}:${tool.name} parity`).toEqual(canonicalize(expected));
      }
    }
  });

  it("matches edge adapter cases (agent.list priority, ref.read defaults, doc.summarize blank need)", async () => {
    const capture = async (profile: Profile, toolName: string, input: Record<string, unknown>) => {
      let lastCall: { method: "GET" | "POST"; endpoint: string; headers: Record<string, string>; body: Record<string, unknown> } | null = null;
      const spy = {
        callTool: async (endpoint: string, body: unknown) => {
          lastCall = { method: "POST", endpoint, headers: {}, body: (body ?? {}) as Record<string, unknown> };
          return { ok: true };
        },
        callToolGet: async (endpoint: string, params: Record<string, string> = {}) => {
          lastCall = { method: "GET", endpoint, headers: {}, body: params };
          return { ok: true };
        },
        callToolWithHeaders: async (endpoint: string, body: unknown, headers: Record<string, string> = {}) => {
          lastCall = { method: "POST", endpoint, headers, body: (body ?? {}) as Record<string, unknown> };
          return { ok: true };
        },
      } as unknown as CoreClient;
      let handler: ((i: Record<string, unknown>) => Promise<unknown>) | undefined;
      registerProfile(
        {
          registerTool: (name: string, _cfg: unknown, cb: (i: Record<string, unknown>) => Promise<unknown>) => {
            if (name === toolName) handler = cb;
          },
        } as unknown as McpServer,
        spy,
        profile,
      );
      expect(handler).toBeDefined();
      await handler!(input);
      const expected = simulateDispatch(lookupTool(catalog, profile, toolName).dispatch, input);
      expect(canonicalize(lastCall)).toEqual(canonicalize(expected));
    };

    await capture("code", "agent.list", { status: "active", role: "reviewer" });
    await capture("code", "ref.read", { ref: "ref:art:123" });
    await capture("code", "doc.summarize", { target: "README.md", type: "overview", need: "   " });
    await capture("code", "workspace.resolve-path", { path: "/repo" });
    await capture("code", "workspace.set-git-context", { session_id: "s1" });
    await capture("workspace", "memory.audit", { extra_ignored: "bad" });
    await capture("core", "kanban.manage", { workspace_id: "ukar", action: "card-get", payload: { id: "CD-1" } });
    await capture("core", "ontology.manage", { action: "query", payload: { q: "x" } });
    await capture("core", "cardtask.manage", { action: "move", payload: { id: "CT-1", to: "doing" } });
  });

  it("matches committed internal/infra/mcphttp/catalog/tool-catalog.json byte-for-byte", () => {
    const here = fileURLToPath(new URL(".", import.meta.url));
    const jsonPath = resolve(here, "..", "..", "..", "internal", "infra", "mcphttp", "catalog", "tool-catalog.json");
    const onDisk = readFileSync(jsonPath, "utf8");
    expect(onDisk).toBe(serializeCatalog(catalog));
  });
});
