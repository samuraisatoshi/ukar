/**
 * Tests for registerCardtaskTools: the description of cardtask.decompose (CD-GROOMING-DET-DELIVERY-DECOMPOSE, task T04).
 *
 * The TypeScript layer has no rule about the deliveries: the core splits the card under card policy v2. The description
 * must say so, because an agent reads it before it calls the tool.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { describe, it, expect, vi } from "vitest";
import { registerCardtaskTools, CARDTASK_TOOL_COUNT } from "./cardtask.js";
import type { CoreClient } from "../coreClient.js";

function setup(): Map<string, string> {
  const client = { callTool: vi.fn(), callToolGet: vi.fn(), health: vi.fn() } as unknown as CoreClient;
  const descriptions = new Map<string, string>();
  const server = new McpServer({ name: "test", version: "0.0.0" });
  vi.spyOn(server, "registerTool").mockImplementation((name: string, config: unknown) => {
    descriptions.set(name, (config as { description?: string }).description ?? "");
    return {} as ReturnType<typeof server.registerTool>;
  });
  registerCardtaskTools(server, client);
  return descriptions;
}

describe("registerCardtaskTools", () => {
  it(`registers exactly ${CARDTASK_TOOL_COUNT} tools`, () => {
    expect(setup().size).toBe(CARDTASK_TOOL_COUNT);
  });

  it("says that under card policy v2 a call with no units makes one task for each delivery of the vault doc", () => {
    const d = setup().get("cardtask.decompose") ?? "";
    expect(d).toContain("Under card policy v2 a call with no units makes one task for each delivery of the vault doc");
  });

  it("says that the call answers 422 when the doc gives no usable list, and that units work as before", () => {
    const d = setup().get("cardtask.decompose") ?? "";
    expect(d).toContain("The call answers HTTP 422 when the doc gives no usable list of deliveries");
    expect(d).toContain("the list has 1 to 4 items");
    expect(d).toContain("A call with units works as before");
    expect(d).toContain("A rerun keeps the tasks that exist");
  });

  it("keeps the older parts of the description", () => {
    const d = setup().get("cardtask.decompose") ?? "";
    expect(d).toContain("RF-15: Decompose a Card into atomic CardTasks, each with a TaskContract.");
    expect(d).toContain("omit to derive one Task per AC");
    expect(d).toContain("Returns the created tasks in draft status.");
  });
});
