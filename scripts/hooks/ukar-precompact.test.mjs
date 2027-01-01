// Tests for scripts/hooks/ukar-precompact.js (CD-MANS-COMPACT-REANCHOR-01).
// Run: `node scripts/hooks/ukar-precompact.test.mjs`
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import http from "node:http";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const HOOK = join(dirname(fileURLToPath(import.meta.url)), "ukar-precompact.js");

function runHook(input, coreUrl) {
  return new Promise((resolve, reject) => {
    const child = spawn(process.execPath, [HOOK], {
      env: { ...process.env, UKAR_CORE_URL: coreUrl },
      stdio: ["pipe", "pipe", "pipe"],
    });
    let stderr = "";
    child.stderr.on("data", (c) => (stderr += c));
    child.on("error", reject);
    child.on("close", (status) => resolve({ status, stderr }));
    child.stdin.write(JSON.stringify(input));
    child.stdin.end();
  });
}

let passed = 0;
async function test(name, fn) {
  await fn();
  passed++;
  process.stdout.write(`ok - ${name}\n`);
}

(async () => {
  await test("offline core exits 0 cleanly (fail open)", async () => {
    const res = await runHook({ session_id: "sess-off", cwd: "/tmp" }, "http://127.0.0.1:9");
    assert.equal(res.status, 0);
  });

  await test("flushes workspace, session, and card_id without mutable card status", async () => {
    const received = [];
    const server = http.createServer((req, res) => {
      let raw = "";
      req.on("data", (c) => (raw += c));
      req.on("end", () => {
        const body = raw ? JSON.parse(raw) : {};
        received.push({ url: req.url, body });
        res.setHeader("Content-Type", "application/json");
        if (req.url === "/tools/workspace.info") {
          res.end(JSON.stringify({ ID: "ukar" }));
          return;
        }
        if (req.url === "/tools/kanban.card-list") {
          res.end(JSON.stringify({ cards: [{ id: "CD-45", status: "doing" }] }));
          return;
        }
        if (req.url === "/tools/episodic.precompact-flush") {
          res.end(JSON.stringify({ ok: true, flushed_checkpoint: true }));
          return;
        }
        res.statusCode = 404;
        res.end("{}");
      });
    });
    await new Promise((r) => server.listen(0, "127.0.0.1", r));
    try {
      const port = server.address().port;
      const res = await runHook({ session_id: "sess-live", cwd: "/repo", trigger: "auto" }, `http://127.0.0.1:${port}`);
      assert.equal(res.status, 0);
      const flush = received.find((x) => x.url === "/tools/episodic.precompact-flush");
      assert.ok(flush, "expected episodic.precompact-flush call");
      assert.equal(flush.body.workspace_id, "ukar");
      assert.equal(flush.body.session_id, "sess-live");
      assert.equal(flush.body.card_id, "CD-45");
      assert.equal("status" in flush.body, false, "must not send mutable card status");
      assert.equal("column" in flush.body, false, "must not send mutable card column");
    } finally {
      server.close();
    }
  });

  process.stdout.write(`${passed} test(s) passed\n`);
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
