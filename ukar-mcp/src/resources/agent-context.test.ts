/**
 * CD-AGENT-CONTEXT-RESOURCE-T02: unit coverage for the two agent-context
 * ResourceTemplates, covering both kinds (epic/card) plus the error path.
 */

import { describe, it, expect, vi } from "vitest";
import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { type CoreClient } from "../coreClient.js";
import { registerAgentContextResources } from "./agent-context.js";

function fakeClient(callTool: CoreClient["callTool"]): CoreClient {
  return { callTool } as unknown as CoreClient;
}

const noopExtra = {} as Parameters<
  Awaited<ReturnType<typeof registerAgentContextResources>>["epic"]["readCallback"]
>[2];

describe("registerAgentContextResources", () => {
  it("kind=epic forwards workspace_id/epic_id and returns the tool JSON", async () => {
    const callTool = vi.fn().mockResolvedValue({ kind: "epic", profile: { Skills: ["go"] }, artifacts: [] });
    const client = fakeClient(callTool);
    const server = new McpServer({ name: "test", version: "0.0.0" });
    const { epic } = registerAgentContextResources(server, client);

    const uri = new URL("ukar://WS-1/agent-context/epic/EP-1");
    const result = await epic.readCallback(uri, { workspace_id: "WS-1", epic_id: "EP-1" }, noopExtra);

    expect(callTool).toHaveBeenCalledWith("kanban.agent-context-resolve", {
      kind: "epic",
      workspace_id: "WS-1",
      epic_id: "EP-1",
    });
    const content = result.contents[0] as { uri: string; text: string };
    expect(content.uri).toBe(uri.href);
    expect(JSON.parse(content.text)).toMatchObject({ kind: "epic" });
  });

  it("kind=card forwards workspace_id/card_id and returns the tool JSON", async () => {
    const callTool = vi
      .fn()
      .mockResolvedValue({ kind: "card", profile: { Skills: ["go"] }, artifacts: ["a.go", "b.go"] });
    const client = fakeClient(callTool);
    const server = new McpServer({ name: "test", version: "0.0.0" });
    const { card } = registerAgentContextResources(server, client);

    const uri = new URL("ukar://WS-1/agent-context/card/CD-1");
    const result = await card.readCallback(uri, { workspace_id: "WS-1", card_id: "CD-1" }, noopExtra);

    expect(callTool).toHaveBeenCalledWith("kanban.agent-context-resolve", {
      kind: "card",
      workspace_id: "WS-1",
      card_id: "CD-1",
    });
    const parsed = JSON.parse((result.contents[0] as { text: string }).text);
    expect(parsed.artifacts).toEqual(["a.go", "b.go"]);
  });

  it("throws when ukar-core returns an McpToolError (e.g. unauthorized workspace)", async () => {
    const callTool = vi.fn().mockResolvedValue({
      isError: true,
      content: [{ type: "text", text: "workspace not authorized" }],
    });
    const client = fakeClient(callTool);
    const server = new McpServer({ name: "test", version: "0.0.0" });
    const { epic } = registerAgentContextResources(server, client);

    const uri = new URL("ukar://WS-1/agent-context/epic/EP-1");
    await expect(epic.readCallback(uri, { workspace_id: "WS-1", epic_id: "EP-1" }, noopExtra)).rejects.toThrow(
      "workspace not authorized",
    );
  });
});
