import assert from "node:assert/strict";
import http from "node:http";
import { describe, it } from "node:test";
import { defaultFetchJson, evaluatePrePushCardGate, normalizeUkarBase } from "./pre-push-card-gate.mjs";

describe("pre-push-card-gate (CD-WSBND-02)", () => {
  it("normalizes IPv4, IPv6, port-only, and URL UKAR_ADDR values", () => {
    assert.equal(normalizeUkarBase(""), "http://127.0.0.1:6583");
    assert.equal(normalizeUkarBase("127.0.0.1:7000"), "http://127.0.0.1:7000");
    assert.equal(normalizeUkarBase("[::1]:6583"), "http://[::1]:6583");
    assert.equal(normalizeUkarBase(":6590"), "http://127.0.0.1:6590");
    assert.equal(normalizeUkarBase("6591"), "http://127.0.0.1:6591");
  });

  it("forwards Authorization Bearer header from UKAR_API_TOKEN", async () => {
    let seenAuth = "";
    const srv = http.createServer((req, res) => {
      seenAuth = req.headers.authorization || "";
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ ok: true }));
    });
    await new Promise((resolve) => srv.listen(0, "127.0.0.1", resolve));
    try {
      const port = srv.address().port;
      await defaultFetchJson(`http://127.0.0.1:${port}/tools/workspace.resolve-path`, { path: "/r" }, "secret-tok");
      assert.equal(seenAuth, "Bearer secret-tok");
    } finally {
      await new Promise((resolve) => srv.close(resolve));
    }
  });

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

  it("returns auth_required instead of no_active_card on HTTP 401/403", async () => {
    for (const status of [401, 403]) {
      const err = new Error(`HTTP ${status}`);
      err.status = status;

      const listAuth = await evaluatePrePushCardGate({
        root: "/repo/ukar",
        commitSubject: "feat: x",
        skipEnv: "",
        fetchJson: async (url) => {
          if (url.endsWith("/tools/workspace.resolve-path")) return { workspace: { ID: "ukar" } };
          throw err;
        },
      });
      assert.equal(listAuth.allowed, true, `status=${status}`);
      assert.equal(listAuth.reason, "auth_required", `status=${status}`);
    }

    const resolveErr = new Error("HTTP 401");
    resolveErr.status = 401;
    const resolveAuth = await evaluatePrePushCardGate({
      root: "/repo/ukar",
      commitSubject: "feat: x",
      skipEnv: "",
      fetchJson: async () => { throw resolveErr; },
    });
    assert.equal(resolveAuth.allowed, true);
    assert.equal(resolveAuth.reason, "auth_required");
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
