// Tests for the context epoch written by ukar-session-context.js (CD-UKAR-RECEIPT-REFERENCE-CONTRACT).
import test from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, existsSync, readdirSync, chmodSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const HOOK = join(dirname(fileURLToPath(import.meta.url)), "ukar-session-context.js");

function run(input, epochDir) {
  return spawnSync("node", [HOOK], {
    input: JSON.stringify(input),
    encoding: "utf8",
    env: { ...process.env, UKAR_EPOCH_DIR: epochDir, UKAR_CORE_URL: "http://127.0.0.1:9" },
    timeout: 20000,
  });
}

test("each SessionStart bumps the epoch of the session", () => {
  const dir = mkdtempSync(join(tmpdir(), "ukar-epoch-"));
  const a = run({ session_id: "sess-1", cwd: "/tmp", source: "startup" }, dir);
  assert.equal(a.status, 0);
  assert.equal(readFileSync(join(dir, "sess-1"), "utf8"), "1");
  run({ session_id: "sess-1", cwd: "/tmp", source: "compact" }, dir);
  run({ session_id: "sess-1", cwd: "/tmp", source: "resume" }, dir);
  assert.equal(readFileSync(join(dir, "sess-1"), "utf8"), "3");
  rmSync(dir, { recursive: true, force: true });
});

test("sessions keep separate epochs and unsafe characters become underscores", () => {
  const dir = mkdtempSync(join(tmpdir(), "ukar-epoch-"));
  run({ session_id: "a/b c", cwd: "/tmp" }, dir);
  run({ session_id: "other", cwd: "/tmp" }, dir);
  assert.deepEqual(readdirSync(dir).sort(), ["a_b_c", "other"]);
  assert.equal(readFileSync(join(dir, "a_b_c"), "utf8"), "1");
  rmSync(dir, { recursive: true, force: true });
});

test("no session id writes nothing and the hook still answers with valid JSON", () => {
  const dir = mkdtempSync(join(tmpdir(), "ukar-epoch-"));
  const r = run({ cwd: "/tmp" }, dir);
  assert.equal(r.status, 0);
  assert.equal(existsSync(join(dir, "x")), false);
  assert.equal(readdirSync(dir).length, 0);
  const out = JSON.parse(r.stdout);
  assert.equal(out.hookSpecificOutput.hookEventName, "SessionStart");
  rmSync(dir, { recursive: true, force: true });
});

test("an unwritable epoch directory never blocks the session (fail open)", () => {
  const dir = mkdtempSync(join(tmpdir(), "ukar-epoch-"));
  chmodSync(dir, 0o500);
  const r = run({ session_id: "sess-2", cwd: "/tmp" }, join(dir, "sub"));
  assert.equal(r.status, 0);
  assert.ok(JSON.parse(r.stdout).hookSpecificOutput.additionalContext.length > 0);
  chmodSync(dir, 0o700);
  rmSync(dir, { recursive: true, force: true });
});
