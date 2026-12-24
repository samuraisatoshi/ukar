/**
 * Tests for registerKanbanIntelTools — the description of kanban.grooming-validate
 * (CD-GROOMING-DET-CARD-SUFFICIENCY, task T03).
 *
 * The TypeScript layer has no rule about the card: the core gives the orders under card policy v2. The description
 * must say so, because an agent reads it before it calls the tool.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { describe, it, expect, vi } from "vitest";
import { registerKanbanIntelTools, KANBAN_INTEL_TOOL_COUNT } from "./kanban_intel.js";
import type { CoreClient } from "../coreClient.js";

function setup(): Map<string, string> {
  const client = { callTool: vi.fn(), callToolGet: vi.fn(), health: vi.fn() } as unknown as CoreClient;
  const descriptions = new Map<string, string>();
  const server = new McpServer({ name: "test", version: "0.0.0" });
  vi.spyOn(server, "registerTool").mockImplementation((name: string, config: unknown) => {
    descriptions.set(name, (config as { description?: string }).description ?? "");
    return {} as ReturnType<typeof server.registerTool>;
  });
  registerKanbanIntelTools(server, client);
  return descriptions;
}

describe("registerKanbanIntelTools", () => {
  it(`registers exactly ${KANBAN_INTEL_TOOL_COUNT} tools`, () => {
    expect(setup().size).toBe(KANBAN_INTEL_TOOL_COUNT);
  });

  it("says that under card policy v2 a card with orders gets them at once, with no model call and no write", () => {
    const d = setup().get("kanban.grooming-validate") ?? "";
    expect(d).toContain("Under card policy v2");
    expect(d).toContain("over a limit of the shape, or not sufficient");
    expect(d).toContain("gets orders at once");
    expect(d).toContain("No model is called and nothing is written");
  });

  // CD-GROOMING-DET-DOC-CHECK: the doc of the card is read once and tested for its shape.
  it("says that a vault doc that is not a spec gets orders, and what the doc check tests", () => {
    const d = setup().get("kanban.grooming-validate") ?? "";
    expect(d).toContain("The check reads the doc once");
    expect(d).toContain("It tests the size, the sections, the numbered steps of Operation and the code blocks");
  });

  // CD-GROOMING-DET-DELIVERY-DECOMPOSE: the list of deliveries gets orders, and the notes about the cardtasks only advise.
  it("says that the list of deliveries gets orders, and that the notes about the cardtasks never block", () => {
    const d = setup().get("kanban.grooming-validate") ?? "";
    expect(d).toContain("an empty list and a list of more than 4 items each get one order");
    expect(d).toContain("an advisory note for each delivery with no active cardtask and for each active cardtask with no delivery");
    expect(d).toContain("A note never blocks the card");
  });

  // CD-GROOMING-DET-STE-CHECK: the same orders come for a text that fails the ASD-STE100 lint.
  it("says that a text that fails the ASD-STE100 lint gets orders, and that a passive voice sentence is only a note", () => {
    const d = setup().get("kanban.grooming-validate") ?? "";
    expect(d).toContain("A text that fails the ASD-STE100 lint gets orders too");
    expect(d).toContain("the description, each criterion and the vault doc");
    expect(d).toContain("A passive voice sentence gives only an advisory note");
  });

  it("keeps the older parts of the description", () => {
    const d = setup().get("kanban.grooming-validate") ?? "";
    expect(d).toContain("blocked=true means the card MUST NOT advance to ready");
    expect(d).toContain("Returns HTTP 404 when the card does not exist.");
  });
});
