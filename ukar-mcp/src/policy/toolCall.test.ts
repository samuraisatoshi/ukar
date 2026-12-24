import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { describe, expect, it } from "vitest";
import { z } from "zod";
import type { CoreClient } from "../coreClient.js";
import { registerProfile, type Profile } from "../profiles.js";
import { classify, normalizeToolName } from "./classes.js";
import { parseProfile } from "./profile.js";
import {
  AGENT_PARAM_KEYS, HOT_PARAM_TOOLS, agentParamsShape, currentToolCall, extendInputSchema, withToolPolicy,
  type ToolCallContext,
} from "./toolCall.js";

type Registered = { name: string; config: { inputSchema?: unknown }; cb: (...a: unknown[]) => unknown };

function fakeServer(): { server: McpServer; tools: Registered[] } {
  const tools: Registered[] = [];
  const server = {
    registerTool: (name: string, config: Registered["config"], cb: Registered["cb"]) => void tools.push({ name, config, cb }),
  };
  return { server: server as unknown as McpServer, tools };
}

const ALL: Profile[] = ["code", "infra", "data", "kanban", "workspace", "system", "security"];

/** Registered tools of every profile, raw and as wrapped with extendSchemas on. */
function registered(): Array<{ name: string; raw: unknown; wrapped: unknown }> {
  const out = new Map<string, { name: string; raw: unknown; wrapped: unknown }>();
  for (const p of ALL) {
    const plain = fakeServer();
    registerProfile(plain.server, {} as CoreClient, p);
    const wrapped = fakeServer();
    withToolPolicy(wrapped.server, { extendSchemas: true });
    registerProfile(wrapped.server, {} as CoreClient, p);
    plain.tools.forEach((t, i) => {
      out.set(t.name, { name: t.name, raw: t.config.inputSchema, wrapped: wrapped.tools[i]?.config.inputSchema });
    });
  }
  return [...out.values()];
}

/** Tokens (chars/4) of a tool's input JSON schema; a schema with no JSON form counts 0. */
function schemaTokens(schema: unknown): number {
  if (schema === undefined) return 0;
  try {
    const obj = schema instanceof z.ZodType ? schema : z.object(schema as Record<string, z.ZodType>);
    return Math.ceil(JSON.stringify(z.toJSONSchema(obj)).length / 4);
  } catch {
    return 0;
  }
}

describe("extendInputSchema", () => {
  it("adds the four agent params to a raw shape and keeps the tool's own key", () => {
    const own = z.boolean().optional();
    const ext = extendInputSchema({ id: z.string(), full: own, format: z.string().optional() });
    const shape = ext.schema as Record<string, unknown>;
    expect(Object.keys(shape).sort()).toEqual(["id", "format", ...AGENT_PARAM_KEYS].sort());
    expect(shape.full).toBe(own);
    expect([...ext.own].sort()).toEqual(["format", "full"]);
  });

  it("extends a ZodObject and still validates the tool's own params", () => {
    const schema = extendInputSchema(z.object({ path: z.string() })).schema as z.ZodObject;
    expect(schema.parse({ path: "a", full: true, cursor: 20 })).toEqual({ path: "a", full: true, cursor: 20 });
    expect(() => schema.parse({ full: true })).toThrow();
  });

  it("leaves any other schema untouched", () => {
    const union = z.union([z.object({ a: z.string() }), z.object({ b: z.string() })]);
    expect(extendInputSchema(union)).toMatchObject({ schema: union, extended: false });
  });

  it("gives every agent param a description under 12 words", () => {
    for (const [k, v] of Object.entries(agentParamsShape())) {
      const d = v.description ?? "";
      expect(d, k).not.toBe("");
      expect(d.split(/\s+/).length, k).toBeLessThan(12);
    }
  });
});

describe("withToolPolicy", () => {
  it("runs each callback inside its tool-call context with the common params", async () => {
    const { server, tools } = fakeServer();
    withToolPolicy(server, { extendSchemas: true });
    let seen: ToolCallContext | undefined;
    server.registerTool("file.read", { inputSchema: { path: z.string() } }, async () => {
      seen = currentToolCall();
      return { content: [] };
    });
    await tools[0]?.cb({ path: "a", fresh: true }, {});
    expect(seen?.tool).toBe("file_read");
    expect(seen?.params).toEqual({ fresh: true });
    expect(Object.keys(tools[0]?.config.inputSchema as object)).toContain("max_chars");
    expect(currentToolCall()).toBeUndefined();
  });

  it("keeps every non-hot schema and every mutation schema as it is", () => {
    const { server, tools } = fakeServer();
    withToolPolicy(server, { extendSchemas: true });
    const schema = { id: z.string(), status: z.string() };
    server.registerTool("cardtask.move", { inputSchema: schema }, async () => ({ content: [] }));
    expect(tools[0]?.config.inputSchema).toBe(schema);
  });

  it("keeps schemas as they are when extendSchemas is false (legacy)", () => {
    const { server, tools } = fakeServer();
    withToolPolicy(server, { extendSchemas: false });
    const schema = { path: z.string() };
    server.registerTool("file.read", { inputSchema: schema }, async () => ({ content: [] }));
    expect(tools[0]?.config.inputSchema).toBe(schema);
  });

  it("extends exactly the hot tools, none of them a mutation or a raw tool", () => {
    const tools = registered();
    const grew = (t: { raw: unknown; wrapped: unknown }) => schemaTokens(t.wrapped) !== schemaTokens(t.raw);
    const changed = tools.filter(grew).map((t) => normalizeToolName(t.name)).sort();
    expect(changed).toEqual([...HOT_PARAM_TOOLS].sort());
    expect(changed.filter((t) => classify(t) === "mutation")).toEqual([]);
  });

  it("adds at most 1,500 tokens to the loaded schemas of all tools", () => {
    const tools = registered();
    const before = tools.reduce((s, t) => s + schemaTokens(t.raw), 0);
    const after = tools.reduce((s, t) => s + schemaTokens(t.wrapped), 0);
    const everyTool = tools.reduce((s, t) => s + schemaTokens(extendInputSchema(t.raw).schema) - schemaTokens(t.raw), 0);
    console.info(`[schema-cost] tools=${tools.length} before=${before} after=${after} added=${after - before} if-every-tool=${everyTool}`);
    expect(after - before).toBeGreaterThan(0);
    expect(after - before).toBeLessThanOrEqual(1500);
  });
});

describe("parseProfile", () => {
  it("defaults to auto, reads explicit lean/legacy, and the off switch wins", () => {
    expect(parseProfile({})).toBe("auto");
    expect(parseProfile({ UKAR_TOOL_PROFILE: "lean" })).toBe("lean");
    expect(parseProfile({ UKAR_TOOL_PROFILE: "legacy" })).toBe("legacy");
    expect(parseProfile({ UKAR_TOOL_PROFILE: "lean", UKAR_TOOL_POLICY: "off" })).toBe("off");
    expect(() => parseProfile({ UKAR_TOOL_PROFILE: "fat" })).toThrow("UKAR_TOOL_PROFILE");
  });
});
