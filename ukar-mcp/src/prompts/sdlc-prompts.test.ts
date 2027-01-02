import { describe, expect, it, vi } from "vitest";
import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { GetPromptResult } from "@modelcontextprotocol/sdk/types.js";
import { type CoreClient } from "../coreClient.js";
import {
  estimateTokens,
  FRONTDOOR_INSTRUCTIONS,
  FRONTDOOR_MAX_TOKENS,
} from "../resources/frontdoor-kernel.js";
import { createServer } from "../server.js";
import { registerSdlcPrompts, SDLC_PROMPT_NAMES } from "./sdlc-prompts.js";

type PromptCallback = (args: Record<string, string | undefined>) => Promise<GetPromptResult>;

function spyPrompts(client: CoreClient) {
  const registered = new Map<string, PromptCallback>();
  const server = {
    registerPrompt: (name: string, _cfg: unknown, cb: PromptCallback) => {
      registered.set(name, cb);
    },
  } as unknown as McpServer;
  registerSdlcPrompts(server, client);
  return registered;
}

describe("front-door instructions and SDLC prompts (CD-SWARM-04)", () => {
  it("keeps front-door instructions within INV-FRONTDOOR-CARD-GATE token budget", () => {
    expect(estimateTokens(FRONTDOOR_INSTRUCTIONS)).toBeLessThanOrEqual(FRONTDOOR_MAX_TOKENS);
    expect(FRONTDOOR_INSTRUCTIONS).toContain("kanban_next-step");
    expect(FRONTDOOR_INSTRUCTIONS).toContain("doing");
    expect(FRONTDOOR_INSTRUCTIONS).toContain("measured");
    expect(FRONTDOOR_INSTRUCTIONS).toContain("two consecutive failures");
    expect(FRONTDOOR_INSTRUCTIONS).toContain("Spock");
    expect(FRONTDOOR_INSTRUCTIONS).toContain("formal-spec");
    expect(FRONTDOOR_INSTRUCTIONS).toContain("workspace_kb");
  });

  it("attaches initialization instructions on every MCP profile", () => {
    const dummy = {} as CoreClient;
    for (const p of ["code", "infra", "data", "kanban", "workspace", "system", "security", "core", "all"] as const) {
      const s = createServer(dummy, p);
      // @modelcontextprotocol/sdk stores server options internally on s.server._options.
      const opts = (s.server as unknown as { _options?: { instructions?: string } })._options;
      expect(opts?.instructions, `profile ${p} instructions`).toBe(FRONTDOOR_INSTRUCTIONS);
    }
  });

  it("registers all seven SDLC stage prompts with playbook and context URIs", async () => {
    const callTool = vi.fn().mockResolvedValue({
      Intent: "review",
      work_type: "bug-fix",
      Blocked: false,
    });
    const prompts = spyPrompts({ callTool } as unknown as CoreClient);
    expect([...prompts.keys()]).toEqual([...SDLC_PROMPT_NAMES]);
    expect(prompts.size).toBe(10);

    const frameRes = await prompts.get("ukar-frame")!({ workspace_id: "ukar-mcp-go" });
    const frameText = frameRes.messages[0].content.type === "text" ? frameRes.messages[0].content.text : "";
    expect(frameText).toContain("ukar-frame");
    expect(frameText).toContain("kanban_card-create");

    const unslopRes = await prompts.get("ukar-unslop")!({ card_id: "CD-1", workspace_id: "ukar-mcp-go" });
    const unslopText = unslopRes.messages[0].content.type === "text" ? unslopRes.messages[0].content.text : "";
    expect(unslopText).toContain("ukar-unslop");
    expect(unslopText).toContain("540 lines");

    const res = await prompts.get("ukar-bugfix")!({
      card_id: "CD-SWARM-04",
      workspace_id: "ukar-mcp-go",
    });
    expect(callTool).toHaveBeenCalledWith("kanban.next-step", {
      card_id: "CD-SWARM-04",
      workspace_id: "ukar-mcp-go",
    });
    const text = res.messages[0].content.type === "text" ? res.messages[0].content.text : "";
    expect(text).toContain("ukar://playbooks/bug-fix");
    expect(text).toContain("ukar://ukar-mcp-go/agent-context/card/CD-SWARM-04");
    expect(text).toContain("Live next-step: intent=review work_type=bug-fix blocked=false.");
  });

  it("degrades gracefully when CoreClient is offline or omitted", async () => {
    const callTool = vi.fn().mockRejectedValue(new Error("offline"));
    const prompts = spyPrompts({ callTool } as unknown as CoreClient);
    const res = await prompts.get("ukar-handoff")!({ workspace_id: "ukar-mcp-go" });
    const text = res.messages[0].content.type === "text" ? res.messages[0].content.text : "";
    expect(text).toContain("ukar-handoff");
    expect(text).toContain("workspace_kb-add");
  });
});
