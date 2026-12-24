// Per-call context of an MCP tool call (tool name, common params) and the registration wrapper
// that adds the agent params to the hot read/search tools only, keeping each tool's own keys.

import { AsyncLocalStorage } from "node:async_hooks";
import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { z } from "zod";
import { normalizeToolName } from "./classes.js";
import { recordToolCall } from "./surfaceTelemetry.js";
import { isPlainObject } from "./tokens.js";

/** Params the policy reads from a call's input when a tool's own schema carries them. */
export const COMMON_PARAM_KEYS = ["format", "fields", "full", "fresh", "max_chars", "cursor"] as const;
export type CommonParamKey = (typeof COMMON_PARAM_KEYS)[number];

/** Params the agent sees; mutations get none (the proxy injects the receipt format itself). */
export const AGENT_PARAM_KEYS = ["full", "fresh", "cursor", "max_chars"] as const;
export type AgentParamKey = (typeof AGENT_PARAM_KEYS)[number];

/** Hot read and search tools that carry the agent params (raw tools are never cut, so none). */
export const HOT_PARAM_TOOLS: ReadonlySet<string> = new Set([
  "file_read", "file_read-section", "file_search", "rag_oracle-search", "domainmap_rag-search",
  "domainmap_query", "kanban_card-get", "cardtask_get", "kanban_card-list", "kanban_sprint-list",
  "cardtask_list",
]);

export function agentParamsShape(): Record<AgentParamKey, z.ZodType> {
  return {
    full: z.boolean().optional().describe("Return the whole result, no cut"),
    fresh: z.boolean().optional().describe("Skip dedupe; use after compaction or outside change"),
    cursor: z.number().int().min(0).optional().describe("Continue a cut result from this item"),
    max_chars: z.number().int().positive().optional().describe("Return up to this many characters"),
  };
}

export interface ToolCallContext {
  readonly tool: string;
  readonly params: Readonly<Record<string, unknown>>;
  readonly ownKeys: ReadonlySet<string>;
  callNo?: number;
}

const store = new AsyncLocalStorage<ToolCallContext>();

/** Context of the MCP tool call being served, or undefined outside one. */
export function currentToolCall(): ToolCallContext | undefined {
  return store.getStore();
}

export function runInToolCall<T>(ctx: ToolCallContext, fn: () => T): T {
  return store.run(ctx, fn);
}

function isZodType(v: unknown): boolean {
  return v !== null && typeof v === "object" && "_zod" in v;
}

interface ZodObjectLike {
  shape: Record<string, unknown>;
  extend(shape: Record<string, z.ZodType>): unknown;
}

function isZodObject(s: unknown): s is ZodObjectLike {
  return isZodType(s) && isPlainObject((s as { shape?: unknown }).shape) &&
    typeof (s as { extend?: unknown }).extend === "function";
}

function isRawShape(s: unknown): s is Record<string, unknown> {
  return isPlainObject(s) && !isZodType(s) && Object.values(s).every(isZodType);
}

export interface ExtendedSchema {
  readonly schema: unknown;
  readonly own: ReadonlySet<string>;
  readonly extended: boolean;
}

/** Adds the missing agent params to a raw shape or a ZodObject; other schemas stay as they are. */
export function extendInputSchema(schema: unknown): ExtendedSchema {
  const agent = agentParamsShape();
  const shape = isZodObject(schema) ? schema.shape : isRawShape(schema) ? schema : undefined;
  if (shape === undefined) return { schema, own: new Set(), extended: false };
  const own = new Set(COMMON_PARAM_KEYS.filter((k) => k in shape));
  const add: Record<string, z.ZodType> = {};
  for (const k of AGENT_PARAM_KEYS) if (!own.has(k)) add[k] = agent[k];
  const next = isZodObject(schema) ? schema.extend(add) : { ...add, ...shape };
  return { schema: next, own, extended: true };
}

export interface PolicyRegistration {
  /** Tools whose schema is neither a raw shape nor a ZodObject (left untouched). */
  readonly untouched: string[];
}

type ToolConfig = { inputSchema?: unknown } & Record<string, unknown>;

/** Wraps registerTool; must run before the tools register (same contract as withCallerContext). */
export function withToolPolicy(server: McpServer, opts: { extendSchemas: boolean }): PolicyRegistration {
  const report: PolicyRegistration = { untouched: [] };
  const original = (server.registerTool as (...a: unknown[]) => unknown).bind(server);
  const replacement = (name: string, config: ToolConfig, cb: unknown): unknown => {
    const tool = normalizeToolName(name);
    let cfg = config;
    let own: ReadonlySet<string> = new Set();
    if (config && config.inputSchema !== undefined) {
      const ext = extendInputSchema(config.inputSchema);
      own = ext.own;
      if (!ext.extended) report.untouched.push(tool);
      else if (opts.extendSchemas && HOT_PARAM_TOOLS.has(tool)) cfg = { ...config, inputSchema: ext.schema };
    }
    if (typeof cb !== "function") return original(name, cfg, cb);
    const wrapped = (...args: unknown[]): unknown => {
      const input = args.length >= 2 && isPlainObject(args[0]) ? args[0] : {};
      const params: Record<string, unknown> = {};
      for (const k of COMMON_PARAM_KEYS) if (input[k] !== undefined) params[k] = input[k];
      const started = performance.now();
      const finish = (res: unknown, failed: boolean): void => {
        const isErr = failed || (isPlainObject(res) && res.isError === true);
        recordToolCall(tool, performance.now() - started, isErr);
      };
      try {
        const out = runInToolCall({ tool, params, ownKeys: own }, () => (cb as (...a: unknown[]) => unknown)(...args));
        if (out !== null && typeof out === "object" && "then" in out && typeof (out as PromiseLike<unknown>).then === "function") {
          return (out as Promise<unknown>).then(
            (v) => { finish(v, false); return v; },
            (err) => { finish(undefined, true); throw err; },
          );
        }
        finish(out, false);
        return out;
      } catch (err) {
        finish(undefined, true);
        throw err;
      }
    };
    return original(name, cfg, wrapped);
  };
  (server as unknown as Record<string, unknown>).registerTool = replacement;
  return report;
}
