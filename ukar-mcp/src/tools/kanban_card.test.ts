/**
 * Tests for registerKanbanCardTools — the descriptions of the five tools that write card text
 * (CD-GROOMING-DET-WRITE-GUARD, task T03).
 *
 * The TypeScript layer has no rule about the text: the core refuses a text over a limit with HTTP 422 under card
 * policy v2. The descriptions must say so, because an agent reads them before it calls the tool.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { describe, it, expect, vi } from "vitest";
import { registerKanbanCardTools, KANBAN_CARD_TOOL_COUNT } from "./kanban_card.js";
import type { CoreClient } from "../coreClient.js";

function setup(): Map<string, string> {
  const client = { callTool: vi.fn(), callToolGet: vi.fn(), health: vi.fn() } as unknown as CoreClient;
  const descriptions = new Map<string, string>();
  const server = new McpServer({ name: "test", version: "0.0.0" });
  vi.spyOn(server, "registerTool").mockImplementation((name: string, config: unknown) => {
    descriptions.set(name, (config as { description?: string }).description ?? "");
    return {} as ReturnType<typeof server.registerTool>;
  });
  registerKanbanCardTools(server, client);
  return descriptions;
}

describe("registerKanbanCardTools — registration", () => {
  it(`registers exactly ${KANBAN_CARD_TOOL_COUNT} tools`, () => {
    expect(setup().size).toBe(KANBAN_CARD_TOOL_COUNT);
  });
});

describe("the tools that write card text say that a text over a limit is refused", () => {
  const cases: Array<[string, string[]]> = [
    // CD-GROOMING-DET-STE-CHECK: each tool also says that the text must pass the STE lint, with the word limit of its kind.
    ["kanban.card-create", ["card policy v2", "1,000 characters", "400 characters", "6 criteria", "HTTP 422", "vault doc", "ASD-STE100 lint", "English", "25 words in a description sentence", "20 in a criterion sentence"]],
    ["kanban.card-update", ["card policy v2", "1,000 characters", "HTTP 422", "nothing of the call is stored", "ASD-STE100 lint", "English", "25 words in a sentence"]],
    ["kanban.card-criteria-add", ["card policy v2", "400 characters", "7th criterion", "HTTP 422", "ASD-STE100 lint", "English", "20 words in a sentence"]],
    ["kanban.card-field-set", ["card policy v2", "1,000 characters", "HTTP 422", "ASD-STE100 lint", "English", "25 words in a sentence"]],
    ["kanban.card-array-op", ["card policy v2", "400 characters", "7th criterion", "HTTP 422", "ASD-STE100 lint", "English", "20 words in a sentence"]],
    // CD-GROOMING-DET-CARD-SUFFICIENCY: the move from grooming to ready.
    ["kanban.card-move", ["card policy v2", "leaves grooming only when it is sufficient", "a title", "40 characters", "vault doc", ".md", "2 criteria", "HTTP 422"]],
  ];
  it.each(cases)("%s", (tool, words) => {
    const description = setup().get(tool);
    expect(description, `${tool} is not registered`).toBeDefined();
    for (const w of words) expect(description).toContain(w);
  });

  it("describes the array tool as it is: add and remove, on the array ac", () => {
    const d = setup().get("kanban.card-array-op") ?? "";
    expect(d).toContain("op add");
    expect(d).toContain("op remove, with index");
    expect(d).toContain("The array is ac");
    expect(d).not.toMatch(/push|pop/);
  });

  it("keeps each description to one short paragraph for the agent", () => {
    const d = setup();
    for (const tool of ["kanban.card-create", "kanban.card-update", "kanban.card-criteria-add", "kanban.card-field-set", "kanban.card-array-op"]) {
      expect(d.get(tool)!.length, `${tool} description length`).toBeLessThan(400);
    }
  });
});
