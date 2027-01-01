// Tests for scripts/lib/ukar-mans-violation.js (CD-MANS-COMPACT-REANCHOR-01).
// Run: `node scripts/lib/ukar-mans-violation.test.mjs`
import assert from "node:assert/strict";
import http from "node:http";
import { reportGovernanceViolationSync } from "./ukar-mans-violation.js";

let passed = 0;
async function test(name, fn) {
  await fn();
  passed++;
  process.stdout.write(`ok - ${name}\n`);
}

(async () => {
  await test("sends governance violation payload to ukar-core", async () => {
    const received = [];
    const server = http.createServer((req, res) => {
      let raw = "";
      req.on("data", (c) => (raw += c));
      req.on("end", () => {
        received.push({ url: req.url, body: JSON.parse(raw) });
        res.setHeader("Content-Type", "application/json");
        res.end(JSON.stringify({ ok: true, recorded: true }));
      });
    });
    await new Promise((r) => server.listen(0, "127.0.0.1", r));
    try {
      const ok = await reportGovernanceViolationSync({
        workspaceId: "ukar",
        sessionId: "sess-1",
        policyId: "redirect-native-read",
        gateType: "guardrails",
        toolName: "Read",
        summary: "Use file_read instead of native Read",
        port: server.address().port,
        timeoutMs: 500,
      });
      assert.equal(ok, true);
      assert.equal(received.length, 1);
      assert.equal(received[0].url, "/tools/episodic.governance-violation");
      assert.equal(received[0].body.policy_id, "redirect-native-read");
      assert.equal(received[0].body.workspace_id, "ukar");
    } finally {
      server.close();
    }
  });

  await test("offline core fails open without throwing", async () => {
    const ok = await reportGovernanceViolationSync({
      workspaceId: "ukar",
      policyId: "no-doing-card",
      gateType: "kanban-gate",
      summary: "No card in doing",
      port: 9,
      timeoutMs: 250,
    });
    assert.equal(ok, false);
  });

  process.stdout.write(`${passed} test(s) passed\n`);
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
