/**
 * Tests for registerWorkspaceCoreTools — the card_policy parameter of workspace.update
 * (EP-GROOMING-DETERMINISM, card CD-GROOMING-DET-POLICY-VERSION, task T03).
 *
 * The TypeScript layer has no rule about the value: it forwards the call as it is, and the core
 * refuses a value that is not v1 and not v2 with HTTP 400. The tests prove that the layer
 * - has the parameter under the contract name card_policy,
 * - sends nothing when the parameter is absent,
 * - never rewrites or hides a value, even a bad one,
 * - returns the 400 of the core as a tool error with its text unchanged.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { describe, it, expect, vi } from "vitest";
import { z } from "zod";
import { registerWorkspaceCoreTools } from "./workspace_core.js";
import type { CoreClient } from "../coreClient.js";

type Registered = {
  schema: Record<string, z.ZodTypeAny>;
  handler: (input: unknown) => Promise<{ isError?: boolean; content: Array<{ type: string; text: string }> }>;
};

function setup(coreAnswer: unknown = { ok: true }) {
  const callTool = vi.fn().mockResolvedValue(coreAnswer);
  const client = { callTool, callToolGet: vi.fn(), health: vi.fn() } as unknown as CoreClient;
  const tools = new Map<string, Registered>();
  const server = new McpServer({ name: "test", version: "0.0.0" });
  vi.spyOn(server, "registerTool").mockImplementation((name: string, config: unknown, handler: unknown) => {
    tools.set(name, {
      schema: (config as { inputSchema?: Record<string, z.ZodTypeAny> }).inputSchema ?? {},
      handler: handler as Registered["handler"],
    });
    return {} as ReturnType<typeof server.registerTool>;
  });
  registerWorkspaceCoreTools(server, client);
  const update = tools.get("workspace.update");
  if (!update) throw new Error("workspace.update is not registered");
  return { tools, update, callTool };
}

describe("workspace.update — card_policy wire contract", () => {
  it("has card_policy (snake case, the contract name) and not cardPolicy", () => {
    const keys = Object.keys(setup().update.schema);
    expect(keys).toContain("card_policy");
    expect(keys).not.toContain("cardPolicy");
  });

  it("keeps every parameter that it had before", () => {
    const keys = Object.keys(setup().update.schema).sort();
    expect(keys).toEqual(
      [
        "addTech", "adoOrg", "adoProject", "adoRepoId", "card_policy", "deployTarget", "description", "directory",
        "gitRoot", "id", "name", "parentWorkspaceId", "primaryLanguage", "removeTech", "repoType", "status",
        "techStack", "vaultRel", "workspaceType",
      ].sort(),
    );
  });

  it("is optional: a call with only the id is valid", () => {
    const schema = z.object(setup().update.schema);
    expect(schema.safeParse({ id: "WS-1" }).success).toBe(true);
  });

  it.each(["v1", "v2"])("accepts %s", (value) => {
    const schema = z.object(setup().update.schema);
    expect(schema.safeParse({ id: "WS-1", card_policy: value }).success).toBe(true);
  });

  it.each([2, true, ["v1"], {}])("refuses a value that is not a string: %j", (value) => {
    const schema = z.object(setup().update.schema);
    expect(schema.safeParse({ id: "WS-1", card_policy: value }).success).toBe(false);
  });
});

describe("workspace.update — card_policy is forwarded as it is", () => {
  it("sends no card_policy when the call has none", async () => {
    const { update, callTool } = setup();
    await update.handler({ id: "WS-1", description: "x" });
    expect(callTool).toHaveBeenCalledTimes(1);
    const [tool, input] = callTool.mock.calls[0];
    expect(tool).toBe("workspace.update");
    expect(input).toEqual({ id: "WS-1", description: "x" });
    expect(input).not.toHaveProperty("card_policy");
  });

  it.each(["v1", "v2"])("sends %s unchanged", async (value) => {
    const { update, callTool } = setup();
    await update.handler({ id: "WS-1", card_policy: value });
    expect(callTool).toHaveBeenCalledWith("workspace.update", { id: "WS-1", card_policy: value });
  });

  it.each(["", "V2", "v3", " v2", "bogus"])("does not rewrite or hide the value %j: the core decides", async (value) => {
    const { update, callTool } = setup();
    // The schema accepts any string, so the call reaches the core and the core answers with the 400.
    expect(z.object(update.schema).safeParse({ id: "WS-1", card_policy: value }).success).toBe(true);
    await update.handler({ id: "WS-1", card_policy: value });
    expect(callTool).toHaveBeenCalledWith("workspace.update", { id: "WS-1", card_policy: value });
  });

  it("returns the 400 of the core as a tool error with its text unchanged", async () => {
    const text = 'HTTP 400: invalid card policy: card_policy "bogus" is not allowed: use "v1" or "v2"';
    const { update } = setup({ isError: true, content: [{ type: "text", text }] });
    const result = await update.handler({ id: "WS-1", card_policy: "bogus" });
    expect(result.isError).toBe(true);
    expect(result.content[0].text).toBe(text);
  });

  it("returns the answer of the core for a good value", async () => {
    const { update } = setup({ ID: "WS-1", Metadata: { card_policy: "v2" } });
    const result = await update.handler({ id: "WS-1", card_policy: "v2" });
    expect(result.isError).toBeUndefined();
    expect(JSON.parse(result.content[0].text)).toEqual({ ID: "WS-1", Metadata: { card_policy: "v2" } });
  });
});
