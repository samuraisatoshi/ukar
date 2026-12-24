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

process.stdout.write(`${n} tests passed\n`);

