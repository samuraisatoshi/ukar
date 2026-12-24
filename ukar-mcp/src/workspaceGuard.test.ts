import { describe, expect, it } from "vitest";
import { extractExplicitWorkspace, needsResolvedWorkspace } from "./workspaceGuard.js";

describe("workspaceGuard implicit workspace entity IDs", () => {
  it("resolves id for workspace-entity mutation tools", () => {
    for (const tool of [
      "workspace.update",
      "workspace.delete",
      "workspace.set-env",
      "workspace.unset-env",
      "workspace.set-active-env",
    ]) {
      expect(extractExplicitWorkspace({ id: " TARL " }, tool)).toBe("TARL");
      expect(needsResolvedWorkspace(tool, { id: "TARL" })).toBe(false);
    }
  });

  it("resolves oldId for workspace.rename", () => {
    expect(extractExplicitWorkspace({ oldId: "TARL", newId: "TARL2" }, "workspace.rename")).toBe("TARL");
    expect(needsResolvedWorkspace("workspace.rename", { oldId: "TARL", newId: "TARL2" })).toBe(false);
  });

  it("does not fall back to id for non-allowlisted tools", () => {
    expect(extractExplicitWorkspace({ id: "CD-1" }, "kanban.card-get")).toBeNull();
    expect(needsResolvedWorkspace("kanban.card-get", { id: "CD-1" })).toBe(true);
  });

  it("prefers explicit workspace_id over implicit id", () => {
    expect(extractExplicitWorkspace({ workspace_id: "UKAR", id: "TARL" }, "workspace.update")).toBe("UKAR");
  });
});
