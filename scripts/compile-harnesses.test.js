import assert from "node:assert";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { compileHarnessFiles, syncHarnesses } from "./compile-harnesses.mjs";

function tmpDir() {
  return fs.mkdtempSync(path.join(os.tmpdir(), "ukar-harness-compile-test-"));
}

let passed = 0;
function test(name, fn) {
  fn();
  passed++;
  process.stdout.write(`ok - ${name}\n`);
}

test("compileHarnessFiles is deterministic and emits all six harness directories", () => {
  const a = compileHarnessFiles();
  const b = compileHarnessFiles();
  assert.deepStrictEqual([...a.files.keys()], [...b.files.keys()]);
  for (const [k, spec] of a.files.entries()) {
    assert.strictEqual(spec.content, b.files.get(k).content, `nondeterministic output for ${k}`);
  }
  for (const dir of ["claude-code/", "antigravity/", "opencode/", "cursor/", "codex/", "grok/", "shared/"]) {
    assert.ok([...a.files.keys()].some((k) => k.startsWith(dir)), `missing harness directory ${dir}`);
  }
});

test("compiled artifacts satisfy workspace, path, token-budget, and Cursor rule invariants", () => {
  const { files } = compileHarnessFiles();
  for (const [rel, spec] of files.entries()) {
    assert.ok(!spec.content.includes("UKAR_WORKSPACE_ID"), `global workspace pin leaked in ${rel}`);
    assert.ok(!spec.content.includes("/Users/"), `personal home path leaked in ${rel}`);
  }

  const skill = files.get("shared/ukar-frontdoor/SKILL.md").content;
  const estTokens = Math.ceil(skill.length / 4);
  assert.ok(estTokens <= 150, `front-door skill exceeds 150 tokens: ${estTokens}`);

  const cursorRule = files.get("cursor/rules/ukar-mode.mdc").content;
  assert.ok(cursorRule.includes("UKAR-MANAGED-CURSOR-RULE"), "missing Cursor rule marker");
  assert.ok(cursorRule.includes("ukar://playbooks/feature"), "missing playbook routing table in Cursor rule");

  const cursorMcp = JSON.parse(files.get("cursor/mcp.http.json").content);
  assert.strictEqual(Object.keys(cursorMcp.mcpServers).length, 7);
  assert.strictEqual(cursorMcp.mcpServers["ukar-code"].url, "http://127.0.0.1:6583/mcp/code");
});

test("syncHarnesses writes cleanly, detects missing/drifted/extra/mode drift, and prunes stale files", () => {
  const outDir = tmpDir();
  try {
    const writeRes = syncHarnesses({ outDir, check: false });
    assert.strictEqual(writeRes.ok, true);
    assert.ok(writeRes.written >= 19);

    const okCheck = syncHarnesses({ outDir, check: true });
    assert.strictEqual(okCheck.ok, true);

    // Drift: mutate Cursor rule.
    const rulePath = path.join(outDir, "cursor/rules/ukar-mode.mdc");
    fs.writeFileSync(rulePath, "tampered\n", "utf8");
    const driftRes = syncHarnesses({ outDir, check: true });
    assert.strictEqual(driftRes.ok, false);
    assert.deepStrictEqual(driftRes.drifted, ["cursor/rules/ukar-mode.mdc"]);

    // Restore and check missing.
    syncHarnesses({ outDir, check: false });
    fs.unlinkSync(path.join(outDir, "codex/config.http.toml"));
    const missRes = syncHarnesses({ outDir, check: true });
    assert.strictEqual(missRes.ok, false);
    assert.deepStrictEqual(missRes.missing, ["codex/config.http.toml"]);

    // Extra stale file.
    syncHarnesses({ outDir, check: false });
    fs.writeFileSync(path.join(outDir, "stale.txt"), "old\n", "utf8");
    const extraRes = syncHarnesses({ outDir, check: true });
    assert.strictEqual(extraRes.ok, false);
    assert.deepStrictEqual(extraRes.extra, ["stale.txt"]);

    // Mode mismatch on grok hook.
    const hookPath = path.join(outDir, "grok/hooks/ukar-card-gate.sh");
    fs.chmodSync(hookPath, 0o644);
    const modeRes = syncHarnesses({ outDir, check: true });
    assert.strictEqual(modeRes.ok, false);
    assert.deepStrictEqual(modeRes.modeMismatch, ["grok/hooks/ukar-card-gate.sh"]);

    // Re-sync removes stale file and restores executable bit.
    const healRes = syncHarnesses({ outDir, check: false });
    assert.strictEqual(healRes.removed, 1);
    assert.strictEqual(syncHarnesses({ outDir, check: true }).ok, true);

    // Symlink at expected path is reported as drift and replaced safely without following it.
    const outside = path.join(os.tmpdir(), `ukar-symlink-target-${Date.now()}.txt`);
    fs.writeFileSync(outside, "untouched\n", "utf8");
    try {
      fs.unlinkSync(rulePath);
      fs.symlinkSync(outside, rulePath);
      const symCheck = syncHarnesses({ outDir, check: true });
      assert.strictEqual(symCheck.ok, false);
      assert.deepStrictEqual(symCheck.drifted, ["cursor/rules/ukar-mode.mdc"]);
      syncHarnesses({ outDir, check: false });
      assert.strictEqual(fs.readFileSync(outside, "utf8"), "untouched\n");
      assert.strictEqual(fs.lstatSync(rulePath).isSymbolicLink(), false);
      assert.strictEqual(syncHarnesses({ outDir, check: true }).ok, true);
    } finally {
      fs.rmSync(outside, { force: true });
    }
  } finally {
    fs.rmSync(outDir, { recursive: true, force: true });
  }
});

console.log(`\n${passed} test(s) passed`);
