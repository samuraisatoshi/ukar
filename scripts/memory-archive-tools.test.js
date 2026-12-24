// scripts/memory-archive-tools.test.js — CD-MEMORY-ARCHIVE-D1: the modes stage and rollback-index of memory-archive.mjs.
// Run: `node scripts/memory-archive-tools.test.js` (exit 0 = pass). Every test works on a throwaway folder.
import assert from "node:assert";
import { mkdirSync, readFileSync, readdirSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { checkState, restore, rollbackIndex, sha256, stage } from "./memory-archive.mjs";
import { FILES, NOW, PINNED, body, cli, finish, project, run, test, tree, withBackup } from "./memory-archive.testkit.js";

test("stage copies the memory folder as it would be after the archive, and writes only to the stage folder", () => {
  const p = project({ ...FILES, "sub/deep.md": body("deep") });
  const link = join(p.memory, "link.md");
  symlinkSync(join(p.memory, "keep.md"), link);
  writeFileSync(join(p.memory, "note.txt"), "not a memory");
  const before = tree(p.memory);
  const stageDir = join(p.root, "stage");
  mkdirSync(stageDir);
  const r = stage({ memoryDir: p.memory, stageDir, names: PINNED, now: NOW });
  assert.deepStrictEqual(readdirSync(stageDir).sort(), ["MEMORY.md", "keep.md", "other.md"], "no accepted file, no link, no .txt, no folder");
  assert.deepStrictEqual([r.copied, r.leaving], [3, 3]);
  assert.strictEqual(sha256(join(stageDir, "MEMORY.md")), sha256(join(p.memory, "MEMORY.md")), "the stage has the index as it is now");
  assert.strictEqual(tree(p.memory), before, "the memory folder is not touched");
});

test("stage refuses a stage folder that is not empty, is a link, or is inside or around the memory folder", () => {
  const p = project(FILES);
  const full = join(p.root, "full");
  mkdirSync(full);
  writeFileSync(join(full, "x.md"), "x");
  assert.throws(() => stage({ memoryDir: p.memory, stageDir: full, names: PINNED, now: NOW }), /must be empty/);
  const inner = join(p.memory, "inner");
  mkdirSync(inner);
  assert.throws(() => stage({ memoryDir: p.memory, stageDir: inner, names: PINNED, now: NOW }), /must not contain each other/);
  assert.throws(() => stage({ memoryDir: p.memory, stageDir: p.root, names: PINNED, now: NOW }), /must not contain each other|must be empty/);
  const real = join(p.root, "real");
  mkdirSync(real);
  symlinkSync(real, join(p.root, "to-real"));
  assert.throws(() => stage({ memoryDir: p.memory, stageDir: join(p.root, "to-real"), names: PINNED, now: NOW }), /must be a real folder/);
});

test("the index rollback puts the old index back only while the index is the one that the rebuild wrote", () => {
  const p = withBackup();
  const dry = rollbackIndex({ memoryDir: p.memory, backup: p.backup, expectSha: p.wrote });
  assert.deepStrictEqual([dry.ok, dry.applied], [true, false]);
  assert.strictEqual(sha256(join(p.memory, "MEMORY.md")), p.wrote, "a dry run changes nothing");
  const done = rollbackIndex({ memoryDir: p.memory, backup: p.backup, expectSha: p.wrote, dryRun: false });
  assert.deepStrictEqual([done.ok, done.applied], [true, true]);
  assert.strictEqual(sha256(join(p.memory, "MEMORY.md")), p.old);
  assert.deepStrictEqual(readdirSync(p.memory).filter((f) => f.includes("rollback")), [], "no temporary file is left");
});

test("the index rollback checks its copy of the backup: a bad copy leaves the index as it is", () => {
  const p = withBackup();
  const copyFile = (from, to) => writeFileSync(to, `${readFileSync(from, "utf8")}x`, { flag: "wx" });
  assert.throws(() => rollbackIndex({ memoryDir: p.memory, backup: p.backup, expectSha: p.wrote, dryRun: false, deps: { copyFile } }), /the copy of the backup does not match it: the index is unchanged/);
  assert.strictEqual(sha256(join(p.memory, "MEMORY.md")), p.wrote);
});

test("the index rollback refuses when the index changed meanwhile, and keeps the newer index", () => {
  const p = withBackup();
  writeFileSync(join(p.memory, "MEMORY.md"), "# a session added a line\n");
  const r = rollbackIndex({ memoryDir: p.memory, backup: p.backup, expectSha: p.wrote, dryRun: false });
  assert.strictEqual(r.ok, false);
  assert.match(r.reason, /the index changed since the rebuild wrote it .*: it is not overwritten/);
  assert.strictEqual(readFileSync(join(p.memory, "MEMORY.md"), "utf8"), "# a session added a line\n");
});

test("the index rollback refuses a bad backup name, a link, a missing backup and a bad hash", () => {
  const p = withBackup();
  const ok = { memoryDir: p.memory, expectSha: p.wrote, dryRun: false };
  assert.throws(() => rollbackIndex({ ...ok, backup: join(p.archiveDir, "a.md") }), /is not a backup of the index/);
  assert.throws(() => rollbackIndex({ ...ok, backup: join(p.root, "MEMORY-145722.md") }), /ENOENT/);
  const link = join(p.root, "MEMORY-111111.md");
  symlinkSync(p.backup, link);
  assert.throws(() => rollbackIndex({ ...ok, backup: link }), /is not a regular file/);
  assert.throws(() => rollbackIndex({ ...ok, backup: p.backup, expectSha: "abc" }), /must be the 64 hex characters/);
  assert.strictEqual(sha256(join(p.memory, "MEMORY.md")), p.wrote);
});

test("the command line: stage and rollback-index", () => {
  const p = withBackup();
  const stageDir = join(p.root, "stage");
  mkdirSync(stageDir);
  const s = cli(p, ["stage", "--memory-dir", p.memory, "--names", PINNED.join(","), "--stage-dir", stageDir]);
  assert.strictEqual(s.code, 0, s.err);
  assert.match(s.out, /STAGED 3 files: the memory folder as it would be after the archive of 3 files/);
  const dry = cli(p, ["rollback-index", "--memory-dir", p.memory, "--backup", p.backup, "--expect-sha", p.wrote]);
  assert.strictEqual(dry.code, 0);
  assert.match(dry.out, /DRY RUN: the index is still the one that the rebuild wrote/);
  const refused = cli(p, ["rollback-index", "--memory-dir", p.memory, "--backup", p.backup, "--expect-sha", "0".repeat(64), "--confirm"]);
  assert.strictEqual(refused.code, 1);
  assert.match(refused.out, /^REFUSED: the index changed since the rebuild wrote it/);
  const done = cli(p, ["rollback-index", "--memory-dir", p.memory, "--backup", p.backup, "--expect-sha", p.wrote, "--confirm"]);
  assert.match(done.out, /INDEX ROLLED BACK/);
  assert.strictEqual(sha256(join(p.memory, "MEMORY.md")), p.old);
});


test("the manifest holds the state that the folder must have after the archive, and check-state finds any other change", () => {
  const p = project(FILES);
  const r = run(p);
  const args = { manifestPath: r.manifestPath, memoryDir: p.memory };
  assert.match(JSON.parse(readFileSync(r.manifestPath, "utf8")).stateAfter, /^[0-9a-f]{16}$/);
  assert.strictEqual(checkState(args).ok, true, "right after the archive");
  writeFileSync(join(p.memory, "brand-new.md"), body("new"));
  assert.strictEqual(checkState(args).ok, false, "a new memory");
  rmSync(join(p.memory, "brand-new.md"));
  assert.strictEqual(checkState(args).ok, true, "the same state again");
  writeFileSync(join(p.memory, "keep.md"), "edited by a session");
  assert.strictEqual(checkState(args).ok, false, "an edited memory");
  writeFileSync(join(p.memory, "keep.md"), FILES["keep.md"]);
  writeFileSync(join(p.memory, "MEMORY.md"), "# another index\n");
  assert.strictEqual(checkState(args).ok, false, "a changed index");
  writeFileSync(join(p.memory, "MEMORY.md"), FILES["MEMORY.md"]);
  restore({ ...args, dryRun: false });
  assert.strictEqual(checkState(args).ok, false, "the files are back, so the folder is not the state after the archive");
});

test("check-state refuses a manifest with no state or a bad state", () => {
  const p = project(FILES);
  const r = run(p);
  const manifest = JSON.parse(readFileSync(r.manifestPath, "utf8"));
  const write = (m) => writeFileSync(join(p.root, "m.json"), JSON.stringify(m));
  write({ ...manifest, stateAfter: undefined });
  assert.throws(() => checkState({ manifestPath: join(p.root, "m.json"), memoryDir: p.memory }), /the manifest has no stateAfter/);
  write({ ...manifest, stateAfter: "zz" });
  assert.throws(() => checkState({ manifestPath: join(p.root, "m.json"), memoryDir: p.memory }), /bad stateAfter/);
});

test("the command line: check-state", () => {
  const p = project(FILES);
  const r = run(p);
  const ok = cli(p, ["check-state", "--manifest", r.manifestPath, "--memory-dir", p.memory]);
  assert.strictEqual(ok.code, 0);
  assert.match(ok.out, /^STATE OK: the memory folder is what it must be after the archive/);
  writeFileSync(join(p.memory, "brand-new.md"), body("new"));
  const changed = cli(p, ["check-state", "--manifest", r.manifestPath, "--memory-dir", p.memory]);
  assert.strictEqual(changed.code, 1);
  assert.match(changed.out, /^STATE CHANGED: a memory was added, edited or removed after the archive/);
});

finish();
