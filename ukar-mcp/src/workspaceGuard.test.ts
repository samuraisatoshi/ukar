import { afterEach, describe, expect, it } from "vitest";
import {
  detectExplicitWorkspaceConflict,
  extractExplicitWorkspace,
  needsResolvedWorkspace,
} from "./workspaceGuard.js";

describe("workspaceGuard implicit workspace entity IDs", () => {
  afterEach(() => {
    delete process.env.UKAR_STRICT_WORKSPACE;
  });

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

  it("detects conflicting workspace_id and workspaceId keys", () => {
    expect(
      detectExplicitWorkspaceConflict({ workspace_id: "WS-A", workspaceId: "WS-B" }, null, "memory.audit"),
    ).toContain("workspace conflict");
    expect(
      detectExplicitWorkspaceConflict({ workspace_id: "WS-A", workspaceId: "ws-a" }, null, "memory.audit"),
    ).toBeNull();
  });

  it("detects conflicting explicit workspace_id and implicit entity id", () => {
    expect(
      detectExplicitWorkspaceConflict({ workspace_id: "WS-A", id: "WS-B" }, null, "workspace.update"),
    ).toContain("workspace conflict");
    expect(
      detectExplicitWorkspaceConflict({ workspace_id: "WS-A", oldId: "WS-B", newId: "WS-C" }, null, "workspace.rename"),
    ).toContain("workspace conflict");
    expect(
      detectExplicitWorkspaceConflict({ workspace_id: "WS-A", id: "ws-a" }, null, "workspace.update"),
    ).toBeNull();
  });

  it("detects pinned UKAR_WORKSPACE_ID mismatch only in strict mode", () => {
    expect(
      detectExplicitWorkspaceConflict({ workspace_id: "WS-B" }, "WS-A", "memory.audit"),
    ).toBeNull();
    process.env.UKAR_STRICT_WORKSPACE = "1";
    expect(
      detectExplicitWorkspaceConflict({ workspace_id: "WS-B" }, "WS-A", "memory.audit"),
    ).toContain("workspace conflict");
    expect(
      detectExplicitWorkspaceConflict({ workspace_id: "ws-a" }, "WS-A", "memory.audit"),
    ).toBeNull();
    expect(
      detectExplicitWorkspaceConflict({ id: "WS-B" }, "WS-A", "workspace.update"),
    ).toContain("workspace conflict");
    expect(
      detectExplicitWorkspaceConflict({ oldId: "WS-B", newId: "WS-C" }, "WS-A", "workspace.rename"),
    ).toContain("workspace conflict");
    expect(
      detectExplicitWorkspaceConflict({ id: "ws-a" }, "WS-A", "workspace.update"),
    ).toBeNull();
  });
});
