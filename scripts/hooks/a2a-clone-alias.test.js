// scripts/hooks/a2a-clone-alias.test.js — node-native tests (CD-A2A-TERMINAL-CLONE-ALIAS).
// Run: `node scripts/hooks/a2a-clone-alias.test.js`.
const assert = require("node:assert");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const cloneAlias = require("./a2a-clone-alias.js");

let n = 0;
function test(name, fn) {
  fn();
  n++;
  process.stdout.write(`ok - ${name}\n`);
}

function tmpRegistry() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "clone-reg"));
  return path.join(dir, "clone-registry.json");
}

test("smallestFreeIndex starts at 2 with an empty set", () => {
  assert.strictEqual(cloneAlias.smallestFreeIndex(new Set()), 2);
});

test("smallestFreeIndex skips taken numbers and fills the first gap", () => {
  assert.strictEqual(cloneAlias.smallestFreeIndex(new Set([2, 3])), 4);
  assert.strictEqual(cloneAlias.smallestFreeIndex(new Set([2, 4])), 3);
});

test("allocateCloneIndex assigns 2 to the first terminal seen for a workspace", () => {
  const reg = tmpRegistry();
  const n2 = cloneAlias.allocateCloneIndex("acme-api", "tty:ttys001", reg);
  assert.strictEqual(n2, 2);
});

test("allocateCloneIndex is stable across repeated calls for the SAME terminal (restart-invariant)", () => {
  const reg = tmpRegistry();
  const first = cloneAlias.allocateCloneIndex("acme-api", "tty:ttys001", reg);
  const second = cloneAlias.allocateCloneIndex("acme-api", "tty:ttys001", reg);
  const third = cloneAlias.allocateCloneIndex("acme-api", "tty:ttys001", reg);
  assert.strictEqual(first, second);
  assert.strictEqual(second, third);
});

test("allocateCloneIndex gives DIFFERENT terminals in the same workspace increasing numbers", () => {
  const reg = tmpRegistry();
  const a = cloneAlias.allocateCloneIndex("acme-api", "tty:ttys001", reg);
  const b = cloneAlias.allocateCloneIndex("acme-api", "tty:ttys002", reg);
  const c = cloneAlias.allocateCloneIndex("acme-api", "tty:ttys003", reg);
  assert.deepStrictEqual([a, b, c], [2, 3, 4]);
});

test("allocateCloneIndex scopes independently per workspace", () => {
  const reg = tmpRegistry();
  const a = cloneAlias.allocateCloneIndex("acme-api", "tty:ttys001", reg);
  const b = cloneAlias.allocateCloneIndex("BACK-END", "tty:ttys001", reg);
  assert.strictEqual(a, 2);
  assert.strictEqual(b, 2, "different workspace, same terminal — independent numbering");
});

test("cloneAlias formats as <workspace-id>-clone-<N>", () => {
  const reg = tmpRegistry();
  assert.strictEqual(cloneAlias.cloneAlias("acme-api", "tty:ttys001", reg), "acme-api-clone-2");
});

test("readRegistry is fail-open for a missing/corrupt file", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "clone-reg-missing"));
  const missing = path.join(dir, "does-not-exist.json");
  assert.deepStrictEqual(cloneAlias.readRegistry(missing), {});
  const corrupt = path.join(dir, "corrupt.json");
  fs.writeFileSync(corrupt, "{not json");
  assert.deepStrictEqual(cloneAlias.readRegistry(corrupt), {});
});

test("terminalKey never throws and returns a non-empty string", () => {
  const key = cloneAlias.terminalKey();
  assert.strictEqual(typeof key, "string");
  assert.ok(key.length > 0);
  assert.ok(key.startsWith("tty:") || key.startsWith("ppid:"), `unexpected key shape: ${key}`);
});

test("allocateCloneIndex survives a registry that already has non-numeric junk for the workspace", () => {
  const reg = tmpRegistry();
  fs.writeFileSync(reg, JSON.stringify({ "acme-api": { "tty:stale": "not-a-number" } }));
  const n2 = cloneAlias.allocateCloneIndex("acme-api", "tty:ttys009", reg);
  assert.strictEqual(n2, 2, "non-numeric junk entries must not block allocation");
});

process.stdout.write(`\n${n} tests passed\n`);
