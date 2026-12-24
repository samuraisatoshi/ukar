// antagonist-gate-test.mjs — CD-ANTAGONIST-ESCALATION-TRACE.
// Node-native tests for checkAntagonistGate's escalation (qa_ask) and trace
// (workspace.kb-add) side effects. Mocks global.fetch; uses diffOverride to
// avoid depending on the real working tree's git diff.
//
// Rodar: node scripts/hooks/antagonist-gate-test.mjs
import assert from "node:assert";
import { checkAntagonistGate } from "../lib/ukar-kanban-gate.js";

let n = 0;
async function test(name, fn) {
  await fn();
  n++;
  process.stdout.write(`ok - ${name}\n`);
}

const UKAR_BASE = "http://127.0.0.1:9999";

// mockFetch records every call and answers by URL suffix; `verdict` is the
// canned kanban.antagonist-challenge response for the current scenario.
function installMockFetch(verdict) {
  const calls = [];
  globalThis.fetch = async (url, opts) => {
    const body = opts?.body ? JSON.parse(opts.body) : {};
    calls.push({ url: String(url), body });
    if (url.endsWith("/tools/cardtask.get")) {
      return jsonResponse({
        id: body.id,
        card_id: "CD-FAKE",
        contract: { postconditions: ["premissa de teste"], card_summary: "resumo" },
      });
    }
    if (url.endsWith("/tools/kanban.card-get")) {
      return jsonResponse({ id: "CD-FAKE", description: "descrição do card", agent: "TEST-AGENT" });
    }
    if (url.endsWith("/tools/kanban.antagonist-challenge")) {
      return jsonResponse(verdict);
    }
    if (url.endsWith("/tools/qa_ask") || url.endsWith("/tools/workspace.kb-add")) {
      return jsonResponse({ ok: true });
    }
    throw new Error(`unexpected fetch: ${url}`);
  };
  return calls;
}

function jsonResponse(obj) {
  return { ok: true, json: async () => obj };
}

function calledWith(calls, urlSuffix) {
  return calls.filter((c) => c.url.endsWith(urlSuffix));
}

await test("refutação real escala via qa_ask e persiste o trace, bloqueando o gate", async () => {
  const calls = installMockFetch({ outcome: "refuted", findings: ["achado 1"], confidence: 0.8 });
  const result = await checkAntagonistGate({
    ukarBase: UKAR_BASE,
    taskId: "CD-FAKE-T01",
    diffOverride: "diff simulado com uma mudança real",
  });
  assert.strictEqual(result.allowed, false);
  assert.strictEqual(calledWith(calls, "/tools/qa_ask").length, 1);
  assert.strictEqual(calledWith(calls, "/tools/workspace.kb-add").length, 1);
});

await test("ausência de achados (not_refuted) auto-passa sem escalar", async () => {
  const calls = installMockFetch({ outcome: "not_refuted" });
  const result = await checkAntagonistGate({
    ukarBase: UKAR_BASE,
    taskId: "CD-FAKE-T02",
    diffOverride: "diff simulado sem problema",
  });
  assert.strictEqual(result.allowed, true);
  assert.strictEqual(calledWith(calls, "/tools/qa_ask").length, 0);
  assert.strictEqual(calledWith(calls, "/tools/workspace.kb-add").length, 1);
});

await test("indeterminado escala via qa_ask e nunca auto-passa", async () => {
  const calls = installMockFetch({ outcome: "indeterminate", indeterminate_kind: "backend_failure", reason: "timeout" });
  const result = await checkAntagonistGate({
    ukarBase: UKAR_BASE,
    taskId: "CD-FAKE-T03",
    diffOverride: "diff simulado com falha de backend",
  });
  assert.strictEqual(result.allowed, false);
  assert.strictEqual(calledWith(calls, "/tools/qa_ask").length, 1);
  assert.strictEqual(calledWith(calls, "/tools/workspace.kb-add").length, 1);
});

process.stdout.write(`\n${n} tests passed\n`);
