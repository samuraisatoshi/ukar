/**
 * Caller context of an MCP tool call (CD-A2A-OPENCODE-SESSION-IDENTITY).
 *
 * OpenCode V2 runs one proxy process per project directory, shared by every
 * conversation of that project, and its parent is the one server process, so
 * neither the process nor its parent id names a conversation. The host does put
 * the conversation id on every tools/call, in the request metadata, and names
 * itself in the initialize handshake (both seen on opencode 2.3.0). The context
 * is carried through AsyncLocalStorage so the forwarders keep calling the core
 * client with only the tool name and body.
 */

import { AsyncLocalStorage } from "node:async_hooks";
import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";

/** Metadata key under which OpenCode V2 sends the conversation id. */
export const OPENCODE_SESSION_META_KEY = "ai.opencode/sessionID";

/** clientInfo.name that OpenCode sends in the initialize handshake. */
const OPENCODE_CLIENT_NAME = "opencode";

/** Prefix of the roster identity; the OpenCode plugin builds the same string. */
export const OPENCODE_SESSION_PREFIX = "opencode-";

export interface CallerContext {
  /** True when the host announced itself as OpenCode in the handshake. */
  readonly openCodeHost: boolean;
  /** The conversation id from the call's metadata, when the host sent one. */
  readonly conversationId?: string;
}

const store = new AsyncLocalStorage<CallerContext>();

/** Caller context of the tool call being served, or undefined outside one. */
export function currentCaller(): CallerContext | undefined {
  return store.getStore();
}

/** Runs `fn` as the given caller; what the registration wrapper does per call. */
export function runWithCaller<T>(caller: CallerContext, fn: () => T): T {
  return store.run(caller, fn);
}

function callerFrom(server: McpServer, extra: unknown): CallerContext {
  const meta = (extra as { _meta?: Record<string, unknown> } | undefined)?._meta;
  const id = meta?.[OPENCODE_SESSION_META_KEY];
  return {
    openCodeHost: server.server.getClientVersion()?.name === OPENCODE_CLIENT_NAME,
    conversationId: typeof id === "string" && id !== "" ? id : undefined,
  };
}

/**
 * Makes every tool callback registered on `server` run inside its own call's
 * caller context. Wraps the two public registration methods, so it must run
 * before the tools are registered.
 */
export function withCallerContext(server: McpServer): void {
  const wrap = (callback: unknown): unknown => {
    if (typeof callback !== "function") return callback;
    return (...args: unknown[]) =>
      runWithCaller(callerFrom(server, args[args.length - 1]), () => callback(...args));
  };
  // Both methods take the callback as their last argument.
  for (const method of ["tool", "registerTool"] as const) {
    const original = (server[method] as (...args: unknown[]) => unknown).bind(server);
    (server as unknown as Record<string, unknown>)[method] = (...args: unknown[]) => {
      const last = args.length - 1;
      return original(...args.slice(0, last), wrap(args[last]));
    };
  }
}
