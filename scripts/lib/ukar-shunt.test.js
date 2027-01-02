import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import {
  DEFAULT_SHUNT_MIN_LINES,
  countFileLines,
  evaluateShuntRead,
  extractUnboundedBashReadTarget,
  resolveShuntConfig,
} from "./ukar-shunt.js";

function makeTempFile(dir, name, lineCount, trailingNewline = true) {
  const full = path.join(dir, name);
  const body = lineCount === 0
    ? ""
    : Array.from({ length: lineCount }, (_, i) => `line ${i + 1}`).join("\n") + (trailingNewline ? "\n" : "");
  fs.writeFileSync(full, body, "utf8");
  return full;
}

test("resolveShuntConfig defaults, overrides, and recovery mode", () => {
  assert.deepStrictEqual(resolveShuntConfig({}), { mode: "block", minLines: DEFAULT_SHUNT_MIN_LINES });
  assert.deepStrictEqual(resolveShuntConfig({ UKAR_SHUNT_MODE: "WARN", UKAR_SHUNT_MIN_LINES: "20" }), { mode: "warn", minLines: 20 });
  assert.deepStrictEqual(resolveShuntConfig({ UKAR_SHUNT_MODE: "off" }), { mode: "off", minLines: 350 });
  assert.deepStrictEqual(resolveShuntConfig({ UKAR_SHUNT_MODE: "invalid", UKAR_SHUNT_MIN_LINES: "-5" }), { mode: "block", minLines: 350 });
  assert.deepStrictEqual(resolveShuntConfig({ UKAR_SHUNT_MODE: "block", UKAR_RECOVERY_MODE: "1" }), { mode: "off", minLines: 350 });
});

test("countFileLines handles empty, exact, missing, and non-trailing-newline files", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "ukar-shunt-test-"));
  try {
    const empty = makeTempFile(dir, "empty.txt", 0);
    const exact = makeTempFile(dir, "exact.txt", 350, true);
    const noNl = makeTempFile(dir, "nonl.txt", 351, false);
    assert.strictEqual(countFileLines(empty), 0);
    assert.strictEqual(countFileLines(exact), 350);
    assert.strictEqual(countFileLines(noNl), 351);
    assert.strictEqual(countFileLines(path.join(dir, "missing.txt")), null);
    assert.strictEqual(countFileLines(dir), null);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test("evaluateShuntRead blocks unbounded large reads and allows targeted/small reads", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "ukar-shunt-test-"));
  try {
    const small = makeTempFile(dir, "small.go", 350);
    const large = makeTempFile(dir, "large.go", 400);

    // Small file allowed.
    assert.strictEqual(evaluateShuntRead({ toolName: "file_read", args: { path: small }, cwd: dir, env: {} }), null);
    assert.strictEqual(evaluateShuntRead({ toolName: "Read", args: { file_path: small }, cwd: dir, env: {} }), null);

    // Large unbounded reads blocked across tool aliases.
    for (const toolName of ["file_read", "mcp__ukar-code__file_read", "ukar-code_file_read"]) {
      const hit = evaluateShuntRead({ toolName, args: { path: large }, cwd: dir, env: {} });
      assert.ok(hit, `expected block for ${toolName}`);
      assert.strictEqual(hit.lines, 400);
      assert.match(hit.message, /doc_summarize/);
      assert.match(hit.message, /file_read-section/);
    }
    assert.ok(evaluateShuntRead({ toolName: "Read", args: { file_path: large }, cwd: dir, env: {} }));

    // Section reads and ranged reads allowed.
    assert.strictEqual(evaluateShuntRead({ toolName: "mcp__ukar-code__file_read-section", args: { path: large }, cwd: dir, env: {} }), null);
    assert.strictEqual(evaluateShuntRead({ toolName: "file_read", args: { path: large, offset: 1, limit: 50 }, cwd: dir, env: {} }), null);
    assert.strictEqual(evaluateShuntRead({ toolName: "Read", args: { file_path: large, limit: 100 }, cwd: dir, env: {} }), null);

    // Bash read detection.
    assert.ok(extractUnboundedBashReadTarget(`cat "${large}"`, dir, 350));
    assert.ok(extractUnboundedBashReadTarget(`less ${large}`, dir, 350));
    assert.strictEqual(extractUnboundedBashReadTarget(`cat ${large} | grep foo`, dir, 350), null);
    assert.strictEqual(extractUnboundedBashReadTarget(`cat ${large} > /tmp/out.txt`, dir, 350), null);
    assert.strictEqual(extractUnboundedBashReadTarget(`head -n 20 ${large}`, dir, 350), null);
    assert.strictEqual(extractUnboundedBashReadTarget(`tail -n 10 ${large}`, dir, 350), null);

    // Custom threshold and off/recovery modes.
    assert.ok(evaluateShuntRead({ toolName: "file_read", args: { path: small }, cwd: dir, env: { UKAR_SHUNT_MIN_LINES: "100" } }));
    assert.strictEqual(evaluateShuntRead({ toolName: "file_read", args: { path: large }, cwd: dir, env: { UKAR_SHUNT_MODE: "off" } }), null);
    assert.strictEqual(evaluateShuntRead({ toolName: "file_read", args: { path: large }, cwd: dir, env: { UKAR_RECOVERY_MODE: "1" } }), null);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
