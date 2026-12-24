import { describe, expect, it } from "vitest";
import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CoreClient } from "../coreClient.js";
import { registerFileManagerReadTools } from "./filemanager_read.js";
import { registerFileManagerCreateTools } from "./filemanager_create.js";
import { registerFileManagerWriteTools } from "./filemanager_write.js";
import { registerFileManagerDeleteTools } from "./filemanager_delete.js";
import { registerFileManagerMoveTools } from "./filemanager_move.js";
import { registerWorkspaceKBTools } from "./workspace_kb.js";

function captureHandlers() {
  const calls: Array<{ tool: string; body: Record<string, unknown> }> = [];
  const handlers = new Map<string, (input: unknown) => Promise<unknown>>();
  const server = {
    registerTool(name: string, _cfg: unknown, cb: (input: unknown) => Promise<unknown>) {
      handlers.set(name, cb);
    },
  } as unknown as McpServer;
  const client = {
    async callTool(tool: string, body: Record<string, unknown>) {
      calls.push({ tool, body });
      return { ok: true };
    },
  } as unknown as CoreClient;

  registerFileManagerReadTools(server, client);
  registerFileManagerCreateTools(server, client);
  registerFileManagerWriteTools(server, client);
  registerFileManagerDeleteTools(server, client);
  registerFileManagerMoveTools(server, client);
  registerWorkspaceKBTools(server, client);

  return { calls, handlers };
}

describe("optional workspace_id forwarding on file_* and workspace.kb-*", () => {
  it("forwards workspace_id for filemanager and workspace.kb tools", async () => {
    const { calls, handlers } = captureHandlers();

    await handlers.get("file.read")!({ workspace_id: "ukar-mcp-go", path: "README.md" });
    await handlers.get("file.create")!({ workspace_id: "ukar-mcp-go", path: "/tmp/a.md", sections: { body: "hi" } });
    await handlers.get("file.edit-lines")!({
      workspace_id: "ukar-mcp-go",
      path: "README.md",
      start_line: 1,
      end_line: 1,
      new_content: "hi",
    });
    await handlers.get("file.delete")!({ workspace_id: "ukar-mcp-go", path: "tmp.txt" });
    await handlers.get("file.move")!({ workspace_id: "ukar-mcp-go", from: "a.txt", to: "b.txt" });
    await handlers.get("workspace.kb-publish")!({ workspace_id: "ukar-mcp-go", kb_id: "kb-1" });

    expect(calls.map((c) => [c.tool, c.body.workspace_id])).toEqual([
      ["file.read", "ukar-mcp-go"],
      ["file.create", "ukar-mcp-go"],
      ["file.edit-lines", "ukar-mcp-go"],
      ["file.delete", "ukar-mcp-go"],
      ["file.move", "ukar-mcp-go"],
      ["workspace.kb-publish", "ukar-mcp-go"],
    ]);
  });
});
