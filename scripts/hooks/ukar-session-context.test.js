// scripts/hooks/ukar-session-context.test.js — CT-STE-10: after a compaction the
// session context starts with the STE reminder, and a normal start has none.
// Run: `node scripts/hooks/ukar-session-context.test.js` (exit 0 = pass).
import assert from "node:assert";
import { spawnSync } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const HOOK_PATH = path.join(__dirname, "ukar-session-context.js");
const REMINDER = "Reminder after compaction: reply in English, ASD-STE100, short sentences.";

function run(source) {
  const res = spawnSync(process.execPath, [HOOK_PATH], {
    input: JSON.stringify({ source, session_id: "ste-test-session", cwd: "/nonexistent-ste-test" }),
    encoding: "utf8",
    timeout: 15000,
  });
  assert.strictEqual(res.status, 0, `hook exit ${res.status}: ${res.stderr}`);
  return JSON.parse(res.stdout).hookSpecificOutput.additionalContext;
}

let n = 0;
function test(name, fn) {
  fn();
  n++;
  process.stdout.write(`ok - ${name}\n`);
}

test("compact source injects the reminder right after the header", () => {
  const ctx = run("compact");
  assert.ok(ctx.startsWith("# UKAR workspace — agent context\n\n" + REMINDER), ctx.slice(0, 200));
});

test("startup source has no reminder", () => {
  assert.ok(!run("startup").includes(REMINDER));
});

import { spawn } from "node:child_process";
import http from "node:http";

async function testAsync(name, fn) {
  await fn();
  n++;
  process.stdout.write(`ok - ${name}\n`);
}

function runAsync(input, coreUrl) {
  return new Promise((resolve, reject) => {
    const child = spawn(process.execPath, [HOOK_PATH], {
      env: { ...process.env, UKAR_CORE_URL: coreUrl },
      stdio: ["pipe", "pipe", "pipe"],
    });
    let stdout = "";
    let stderr = "";
    child.stdout.on("data", (c) => (stdout += c));
    child.stderr.on("data", (c) => (stderr += c));
    child.on("error", reject);
    child.on("close", (status) => resolve({ status, stdout, stderr }));
    child.stdin.write(JSON.stringify(input));
    child.stdin.end();
  });
}

await testAsync("compact source injects live Kanban rule, latest checkpoint, and MANS antigens", async () => {
  const server = http.createServer((req, res) => {
    res.setHeader("Content-Type", "application/json");
    if (req.url === "/tools/workspace.info") {
      res.end(JSON.stringify({ ID: "ukar", PrimaryLanguage: "go" }));
      return;
    }
    if (req.url === "/tools/episodic.reanchor-brief") {
      res.end(JSON.stringify({
        ok: true,
        markdown: "## Post-compaction re-anchor\n- Live Kanban doing: CD-45 (doing: Guard)\n- Verify live card state with `kanban_card-get`.\n- Latest MANS checkpoint: [2027-01-01T15:00:00Z] status=paused\n- Active antigen: Avoid native Read",
      }));
      return;
    }
    if (req.url === "/tools/context.compact-resume") {
      res.end(JSON.stringify({
        packet: { current_action: "Run Go race tests", decisions: ["Keep card state in Kanban"], dead_ends: ["Store column in MANS"] },
      }));
      return;
    }
    res.end(JSON.stringify({ cards: [] }));
  });
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  try {
    const port = server.address().port;
    const res = await runAsync(
      { source: "compact", session_id: "reanchor-test", cwd: "/tmp" },
      `http://127.0.0.1:${port}`,
    );
    assert.strictEqual(res.status, 0, res.stderr);
    const ctx = JSON.parse(res.stdout).hookSpecificOutput.additionalContext;
    assert.ok(ctx.includes("kanban_card-get"), "missing kanban_card-get reminder");
    assert.ok(ctx.includes("status=paused"), "missing latest checkpoint");
    assert.ok(ctx.includes("Avoid native Read"), "missing active antigen");
    assert.ok(ctx.includes("Run Go race tests"), "missing next action");
  } finally {
    server.close();
  }
});

process.stdout.write(`${n} tests passed\n`);

