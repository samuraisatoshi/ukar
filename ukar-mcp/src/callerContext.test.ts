/**
 * Caller context of a tool call (CD-A2A-OPENCODE-SESSION-IDENTITY).
 *
 * A real McpServer and Client talk over the SDK's in-memory transport, so the
 * handshake (clientInfo) and the request metadata travel the way a host sends
 * them. Only the host's identity and metadata are simulated.
 */

import { describe, it, expect } from "vitest";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { InMemoryTransport } from "@modelcontextprotocol/sdk/inMemory.js";
import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { z } from "zod";
import {
  currentCaller,
  OPENCODE_SESSION_META_KEY,
  runWithCaller,
  withCallerContext,
  type CallerContext,
} from "./callerContext.js";

const delay = (ms: number): Promise<void> => new Promise((r) => setTimeout(r, ms));

/** Connects a client named `clientName` to a server whose tools record the caller they ran for. */
async function connect(clientName: string): Promise<{
  client: Client;
  seen: Array<{ tool: string; caller: CallerContext | undefined }>;
}> {
  const seen: Array<{ tool: string; caller: CallerContext | undefined }> = [];
  const server = new McpServer({ name: "test", version: "0.0.0" });
  withCallerContext(server);
  // The two registration forms the tool modules use.
  server.tool("plain", "no input", async () => {
    seen.push({ tool: "plain", caller: currentCaller() });
    return { content: [{ type: "text" as const, text: "ok" }] };
  });
  server.tool("with_input", "has input", { wait_ms: z.number() }, async ({ wait_ms }) => {
    await delay(wait_ms);
    seen.push({ tool: "with_input", caller: currentCaller() });
    return { content: [{ type: "text" as const, text: "ok" }] };
  });
  server.registerTool("registered", { description: "registerTool form", inputSchema: {} }, async () => {
    seen.push({ tool: "registered", caller: currentCaller() });
    return { content: [{ type: "text" as const, text: "ok" }] };
  });
  const [clientSide, serverSide] = InMemoryTransport.createLinkedPair();
  const client = new Client({ name: clientName, version: "1.0.0" });
  await Promise.all([server.connect(serverSide), client.connect(clientSide)]);
  return { client, seen };
}

describe("caller context of a tool call", () => {
  it("is undefined outside a call", () => {
    expect(currentCaller()).toBeUndefined();
  });

  it("carries the conversation id of an OpenCode call, for every registration form", async () => {
    const { client, seen } = await connect("opencode");
    const meta = { [OPENCODE_SESSION_META_KEY]: "ses_abc" };
    await client.callTool({ name: "plain", arguments: {}, _meta: meta });
    await client.callTool({ name: "with_input", arguments: { wait_ms: 0 }, _meta: meta });
    await client.callTool({ name: "registered", arguments: {}, _meta: meta });
    expect(seen.map((s) => s.caller)).toEqual([
      { openCodeHost: true, conversationId: "ses_abc" },
      { openCodeHost: true, conversationId: "ses_abc" },
      { openCodeHost: true, conversationId: "ses_abc" },
    ]);
  });

  it("marks an OpenCode call without the metadata as OpenCode with no conversation", async () => {
    const { client, seen } = await connect("opencode");
    await client.callTool({ name: "plain", arguments: {} });
    await client.callTool({ name: "plain", arguments: {}, _meta: { [OPENCODE_SESSION_META_KEY]: "" } });
    await client.callTool({ name: "plain", arguments: {}, _meta: { [OPENCODE_SESSION_META_KEY]: 42 } });
    for (const s of seen) expect(s.caller).toEqual({ openCodeHost: true, conversationId: undefined });
  });

  it("does not treat another host as OpenCode, whatever its metadata says", async () => {
    const { client, seen } = await connect("claude-code");
    await client.callTool({ name: "plain", arguments: {}, _meta: { [OPENCODE_SESSION_META_KEY]: "ses_x" } });
    expect(seen[0].caller?.openCodeHost).toBe(false);
  });

  it("keeps concurrent calls of different conversations apart inside one process", async () => {
    const { client, seen } = await connect("opencode");
    const call = (id: string, waitMs: number) =>
      client.callTool({ name: "with_input", arguments: { wait_ms: waitMs }, _meta: { [OPENCODE_SESSION_META_KEY]: id } });
    // The slow call starts first and finishes last, so the contexts interleave.
    await Promise.all([call("ses_slow", 60), call("ses_fast", 5), call("ses_mid", 25)]);
    expect(seen.map((s) => s.caller?.conversationId)).toEqual(["ses_fast", "ses_mid", "ses_slow"]);
  });

  it("runWithCaller makes the caller visible to nested async work and restores it after", async () => {
    const caller: CallerContext = { openCodeHost: true, conversationId: "ses_run" };
    const inside = await runWithCaller(caller, async () => {
      await delay(1);
      return currentCaller();
    });
    expect(inside).toEqual(caller);
    expect(currentCaller()).toBeUndefined();
  });
});
