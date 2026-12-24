import assert from "node:assert/strict";
import { describe, it } from "node:test";
import { evaluatePrePushCardGate } from "./pre-push-card-gate.mjs";

describe("pre-push-card-gate (CD-WSBND-02)", () => {
  it("allows explicit override via UKAR_SKIP_CARD_GATE=1", async () => {
    const res = await evaluatePrePushCardGate({
      root: "/repo/ukar",
      commitSubject: "feat: uncarded change",
      skipEnv: "1",
      fetchJson: async () => { throw new Error("should not be called"); },
    });
    assert.equal(res.allowed, true);
    assert.equal(res.reason, "override");
  });

  it("allows revert and release commit subjects without daemon queries", async () => {
    for (const subj of ["revert(parabok): remove coupling", 'Revert "bad change"', "release(v1.13.0): bump"]) {
      const res = await evaluatePrePushCardGate({
        root: "/repo/ukar",
        commitSubject: subj,
        skipEnv: "",
        fetchJson: async () => { throw new Error("should not be called"); },
      });
      assert.equal(res.allowed, true, subj);
      assert.equal(res.reason, "exempt_subject");
    }
  });

  it("fails open when ukar-core is offline or repo is unregistered", async () => {
    const offline = await evaluatePrePushCardGate({
      root: "/repo/ukar",
      commitSubject: "feat: x",
      skipEnv: "",
      fetchJson: async () => { throw new Error("ECONNREFUSED"); },
    });
    assert.equal(offline.allowed, true);
    assert.equal(offline.reason, "daemon_offline");

    const unreg = await evaluatePrePushCardGate({
      root: "/repo/other",
      commitSubject: "feat: x",
      skipEnv: "",
      fetchJson: async () => ({ workspace: null }),
    });
    assert.equal(unreg.allowed, true);
    assert.equal(unreg.reason, "unregistered_repo");
  });

  it("allows push when an active doing or review card exists in the workspace", async () => {
    const res = await evaluatePrePushCardGate({
      root: "/repo/ukar",
      commitSubject: "feat: work in progress",
      skipEnv: "",
      fetchJson: async (url, body) => {
        if (url.endsWith("/tools/workspace.resolve-path")) return { workspace: { ID: "ukar" } };
        if (url.endsWith("/tools/kanban.card-list") && body.status === "doing") return { cards: [{ id: "CD-WSBND-02" }] };
        return { cards: [] };
      },
    });
    assert.equal(res.allowed, true);
    assert.equal(res.reason, "active_doing_card");
  });

  it("allows push when HEAD references a valid card in the same workspace", async () => {
    const res = await evaluatePrePushCardGate({
      root: "/repo/ukar",
      commitSubject: "feat(security): enforce gate (CD-WSBND-02)",
      skipEnv: "",
      fetchJson: async (url, body) => {
        if (url.endsWith("/tools/workspace.resolve-path")) return { workspace: { ID: "ukar" } };
        if (url.endsWith("/tools/kanban.card-list")) return { cards: [] };
        if (url.endsWith("/tools/kanban.card-get") && body.id === "CD-WSBND-02" && body.workspace_id === "ukar") {
          return { id: "CD-WSBND-02", status: "done" };
        }
        throw new Error("not found");
      },
    });
    assert.equal(res.allowed, true);
    assert.equal(res.reason, "head_card_ref");
  });

  it("blocks uncarded external push into a registered workspace", async () => {
    const res = await evaluatePrePushCardGate({
      root: "/repo/ukar",
      commitSubject: "feat(parabok): unauthorized direct push",
      skipEnv: "",
      fetchJson: async (url) => {
        if (url.endsWith("/tools/workspace.resolve-path")) return { workspace: { ID: "ukar" } };
        if (url.endsWith("/tools/kanban.card-list")) return { cards: [] };
        throw new Error("not found");
      },
    });
    assert.equal(res.allowed, false);
    assert.equal(res.reason, "no_active_card");
    assert.ok(res.note && res.note.includes("BLOCKED"));
  });
});
