// scripts/lib/ukar-kanban-gate.test.js — node-native tests for
// checkAdhocCoverageGate (CD-ADHOC-COVERAGE-GATE / EP-ADHOC-PROBLEM-CATALOG).
// Run: `node scripts/lib/ukar-kanban-gate.test.js` (exit 0 = pass).
import assert from "node:assert";
import { checkAdhocCoverageGate } from "./ukar-kanban-gate.js";

let n = 0;
async function test(name, fn) {
  await fn();
  n++;
  process.stdout.write(`ok - ${name}\n`);
}

const DIFF_WITH_ADHOC = [
  "diff --git a/scripts/ad-hoc/clear-cache.sh b/scripts/ad-hoc/clear-cache.sh",
  "new file mode 100755",
  "index 0000000..1111111",
].join("\n");

const DIFF_WITHOUT_ADHOC = [
  "diff --git a/internal/app/kb/kb_service.go b/internal/app/kb/kb_service.go",
  "index 2222222..3333333 100644",
].join("\n");

// Installs a fetch stub for the duration of fn and restores the original
// afterwards, regardless of outcome — never leaks a stub into later tests.
async function withFetchStub(handler, fn) {
  const original = globalThis.fetch;
  globalThis.fetch = handler;
  try {
    await fn();
  } finally {
    globalThis.fetch = original;
  }
}

function jsonResponse(body, ok = true) {
  return { ok, json: async () => body };
}

await test("blocks when an ad-hoc file in the diff has no covering published entry", async () => {
  await withFetchStub(
    async () => jsonResponse([]), // no published adhoc entries at all
    async () => {
      const result = await checkAdhocCoverageGate({
        ukarBase: "http://stub", workspaceId: "W", taskId: "T01", diffOverride: DIFF_WITH_ADHOC,
      });
      assert.strictEqual(result.allowed, false);
      assert.ok(result.message.includes("scripts/ad-hoc/clear-cache.sh"), "message should name the uncovered file");
    },
  );
});

await test("allows immediately when the diff touches no ad-hoc path (no fetch call)", async () => {
  let called = false;
  await withFetchStub(
    async () => { called = true; return jsonResponse([]); },
    async () => {
      const result = await checkAdhocCoverageGate({
        ukarBase: "http://stub", workspaceId: "W", taskId: "T01", diffOverride: DIFF_WITHOUT_ADHOC,
      });
      assert.strictEqual(result.allowed, true);
    },
  );
  assert.strictEqual(called, false, "must never call the KB list endpoint when no ad-hoc file is in the diff");
});

await test("allows when ANY published adhoc entry lists the file's path: tag", async () => {
  await withFetchStub(
    async () => jsonResponse([
      { problem: "cache corrompido", solution: "limpar", tags: ["adhoc", "path:scripts/ad-hoc/clear-cache.sh"] },
    ]),
    async () => {
      const result = await checkAdhocCoverageGate({
        ukarBase: "http://stub", workspaceId: "W", taskId: "T01", diffOverride: DIFF_WITH_ADHOC,
      });
      assert.strictEqual(result.allowed, true);
    },
  );
});

await test("fails open when the KB list endpoint is unreachable", async () => {
  await withFetchStub(
    async () => { throw new Error("network down"); },
    async () => {
      const result = await checkAdhocCoverageGate({
        ukarBase: "http://stub", workspaceId: "W", taskId: "T01", diffOverride: DIFF_WITH_ADHOC,
      });
      assert.strictEqual(result.allowed, true);
    },
  );
});

await test("fails open when the KB list endpoint returns a non-ok response", async () => {
  await withFetchStub(
    async () => jsonResponse({ error: "boom" }, false),
    async () => {
      const result = await checkAdhocCoverageGate({
        ukarBase: "http://stub", workspaceId: "W", taskId: "T01", diffOverride: DIFF_WITH_ADHOC,
      });
      assert.strictEqual(result.allowed, true);
    },
  );
});

await test("allows immediately when taskId is missing (no fetch call)", async () => {
  let called = false;
  await withFetchStub(
    async () => { called = true; return jsonResponse([]); },
    async () => {
      const result = await checkAdhocCoverageGate({ ukarBase: "http://stub", workspaceId: "W", diffOverride: DIFF_WITH_ADHOC });
      assert.strictEqual(result.allowed, true);
    },
  );
  assert.strictEqual(called, false);
});

process.stdout.write(`# ${n} passed\n`);
