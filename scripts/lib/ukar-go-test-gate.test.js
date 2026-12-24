// scripts/lib/ukar-go-test-gate.test.js — node-native tests for runGoTest (CD-KANBAN-REVIEW-GATE-GO-CACHE).
// Run: `node scripts/lib/ukar-go-test-gate.test.js` (exit 0 = pass). The real-cache tests need the go tool.
import assert from "node:assert";
import { mkdtempSync, mkdirSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { runGoTest, runGroup, goTestArgs, goTestCommand, GO_TEST_TIMEOUT, isNonGoUnit } from "./ukar-go-test-gate.js";

let n = 0;
async function test(name, fn) {
  await fn();
  n++;
  process.stdout.write(`ok - ${name}\n`);
}
const sleep = ms => new Promise(r => setTimeout(r, ms));
const groupAlive = pid => { try { process.kill(-pid, 0); return true; } catch (e) { return e.code !== "ESRCH"; } };

await test("the command can use the test cache and has the shared timeout", () => {
  const cmd = goTestCommand("internal/infra/httpapi");
  assert.strictEqual(cmd, `go test -timeout ${GO_TEST_TIMEOUT} ./internal/infra/httpapi/...`);
  assert.ok(!cmd.includes("-count"), "-count=1 turns the cache off");
});

await test("exit 0 passes, and the gate runs the go binary in the repo root with no shell", async () => {
  let seen;
  const r = await runGoTest("internal/x", "/repo", { run: async (file, args, o) => { seen = { file, args, o }; return { code: 0 }; } });
  assert.deepStrictEqual(r, { passed: true });
  assert.strictEqual(seen.file, "go");
  assert.strictEqual(["go", ...seen.args].join(" "), goTestCommand("internal/x"));
  assert.strictEqual(seen.o.cwd, "/repo");
  assert.strictEqual(seen.o.timeoutMs, 35_000);
});

await test("a failure refuses with the go test output", async () => {
  const r = await runGoTest("internal/x", "/repo", { run: async () => ({ code: 1, output: "--- FAIL: TestX" }) });
  assert.strictEqual(r.passed, false);
  assert.match(r.output, /--- FAIL: TestX/);
});

await test("a timeout refuses and gives the exact command that fills the cache", async () => {
  const r = await runGoTest("internal/x", "/repo", { run: async () => ({ code: null, timedOut: true, output: "" }) });
  assert.strictEqual(r.passed, false);
  assert.ok(r.output.includes(`In /repo run: ${goTestCommand("internal/x")}`), r.output);
});

await test("a JS unit is not a Go package, and a Go package or a mistyped unit still is", () => {
  const root = mkdtempSync(join(tmpdir(), "ukar-non-go-unit-"));
  try {
    mkdirSync(join(root, "scripts", "lib"), { recursive: true });
    writeFileSync(join(root, "scripts", "lib", "gate.js"), "");
    mkdirSync(join(root, "internal", "pkg"), { recursive: true });
    writeFileSync(join(root, "internal", "pkg", "a.go"), "package pkg\n");
    assert.strictEqual(isNonGoUnit("scripts/lib/gate", root), true);
    assert.strictEqual(isNonGoUnit("internal/pkg", root), false);
    assert.strictEqual(isNonGoUnit("internal/pkgg", root), false, "a typo matches no file, so the gate refuses");
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

// Real go: a slow passing package passes fast from the cache; a source change or a failure refuses.
const dir = mkdtempSync(join(tmpdir(), "ukar-go-test-gate-"));
try {
  writeFileSync(join(dir, "go.mod"), "module gatecache\n\ngo 1.21\n");

  // A comment change gives the same test binary, so Go keeps the cached pass. A code change makes a new run.
  const write = (body, secs = 3) => {
    writeFileSync(join(dir, "slow_test.go"),
      `package gatecache\n\nimport (\n\t"testing"\n\t"time"\n)\n\nfunc TestSlow(t *testing.T) {\n\ttime.Sleep(${secs} * time.Second)\n${body}}\n`);
  };
  write("");
  writeFileSync(join(dir, "gatecache.go"), "package gatecache\n");
  const fill = await runGoTest(".", dir, { waitMs: 120_000 });
  assert.deepStrictEqual(fill, { passed: true }, fill.output);

  await test("real go: after a passing run, a slow package passes from the cache", async () => {
    const t0 = Date.now();
    const r = await runGoTest(".", dir, { waitMs: 2_000 });
    assert.deepStrictEqual(r, { passed: true }, r.output);
    assert.ok(Date.now() - t0 < 2_000);
  });

  await test("real go: a source change after the pass makes a new run, and the short wait refuses", async () => {
    write("", 4);
    const r = await runGoTest(".", dir, { waitMs: 1_500 });
    assert.strictEqual(r.passed, false);
    assert.match(r.output, /no cached pass/);
  });

  await test("real go: after a timeout, no process of the go test run stays alive", async () => {
    write("", 6);
    const t0 = Date.now();
    const r = await runGroup("go", goTestArgs("."), { cwd: dir, timeoutMs: 1_500 });
    assert.strictEqual(r.timedOut, true);
    assert.ok(Date.now() - t0 < 4_000, "the gate answers soon after its wait");
    await sleep(300);
    assert.strictEqual(groupAlive(r.pid), false, `process group ${r.pid} is still alive`);
  });

  await test("real go: a failing test refuses, and a second try refuses too (no failure is cached)", async () => {
    write("\tt.Fatal(\"broken\")\n");
    for (let i = 0; i < 2; i++) {
      const r = await runGoTest(".", dir, { waitMs: 120_000 });
      assert.strictEqual(r.passed, false);
      assert.match(r.output, /broken|FAIL/);
    }
  });
} finally {
  rmSync(dir, { recursive: true, force: true });
}

process.stdout.write(`${n} tests passed\n`);
