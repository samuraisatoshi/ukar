// scripts/memory-archive.test.js — CD-MEMORY-ARCHIVE-D1: the tool that archives named memory files with a verified copy.
// Run: `node scripts/memory-archive.test.js` (exit 0 = pass). Every test works on a throwaway folder, never on a real memory folder.
import assert from "node:assert";
import { existsSync, lstatSync, mkdirSync, readFileSync, readdirSync, renameSync, rmSync, statSync, symlinkSync, utimesSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { archive, classify, formatPlan, main, plan, restore, sha256 } from "./memory-archive.mjs";
import { DAY, FILES, NOW, PINNED, body, cli, finish, project, run, test, tree } from "./memory-archive.testkit.js";

test("the happy path: the pinned files are copied, checked, listed in a manifest and then removed", () => {
  const p = project(FILES);
  const before = Object.fromEntries(PINNED.map((f) => [f, sha256(join(p.memory, f))]));
  const r = run(p);
  assert.deepStrictEqual(r.archived, PINNED);
  assert.match(r.dest, /memory-archive\/2026-12-01\/topics-\d{6}$/);
  for (const f of PINNED) {
    assert.ok(!existsSync(join(p.memory, f)), `${f} is out of the memory folder`);
    assert.strictEqual(sha256(join(r.dest, f)), before[f]);
  }
  const manifest = JSON.parse(readFileSync(r.manifestPath, "utf8"));
  assert.deepStrictEqual(manifest.files.map((f) => f.name), PINNED);
  assert.deepStrictEqual(manifest.files.map((f) => f.sha256), PINNED.map((f) => before[f]));
  assert.strictEqual(statSync(r.manifestPath).mode & 0o777, 0o600);
  assert.deepStrictEqual(readdirSync(r.dest).sort(), [...PINNED, ...PINNED.map((f) => `${f}.original`), "manifest.json"].sort(), "the archive holds the copy, the held original and the manifest");
  for (const f of PINNED) assert.strictEqual(sha256(join(r.dest, `${f}.original`)), before[f], "the original is kept, never deleted");
});

test("a file that is not in the list is never touched, also when it is old and eligible (decoys)", () => {
  const p = project({ ...FILES, "sub/a.md": body("nested a"), "a.md.bak": "x", "A2.md": body("similar") });
  const decoys = { keep: sha256(join(p.memory, "keep.md")), other: sha256(join(p.memory, "other.md")), nested: sha256(join(p.memory, "sub/a.md")), bak: sha256(join(p.memory, "a.md.bak")), similar: sha256(join(p.memory, "A2.md")), index: sha256(join(p.memory, "MEMORY.md")) };
  run(p);
  assert.deepStrictEqual(readdirSync(p.memory).sort(), ["A2.md", "MEMORY.md", "a.md.bak", "keep.md", "other.md", "sub"]);
  assert.strictEqual(sha256(join(p.memory, "keep.md")), decoys.keep);
  assert.strictEqual(sha256(join(p.memory, "other.md")), decoys.other);
  assert.strictEqual(sha256(join(p.memory, "sub/a.md")), decoys.nested);
  assert.strictEqual(sha256(join(p.memory, "a.md.bak")), decoys.bak);
  assert.strictEqual(sha256(join(p.memory, "A2.md")), decoys.similar);
  assert.strictEqual(sha256(join(p.memory, "MEMORY.md")), decoys.index);
});

test("a missing file is skipped with a reason and the others are archived", () => {
  const p = project(FILES);
  const r = run(p, { names: ["a.md", "gone.md", "b.md"] });
  assert.deepStrictEqual(r.archived, ["a.md", "b.md"]);
  assert.deepStrictEqual(r.skipped.map((s) => [s.name, s.reason]), [["gone.md", "missing"]]);
});

test("a symbolic link is skipped, and the link and its target stay", () => {
  const p = project(FILES);
  const outside = join(p.root, "outside.md");
  writeFileSync(outside, "secret");
  rmSync(join(p.memory, "b.md"));
  symlinkSync(outside, join(p.memory, "b.md"));
  const r = run(p);
  assert.deepStrictEqual(r.archived, ["a.md", "c.md"]);
  assert.strictEqual(r.skipped[0].reason, "a symbolic link");
  assert.ok(lstatSync(join(p.memory, "b.md")).isSymbolicLink());
  assert.strictEqual(readFileSync(outside, "utf8"), "secret");
});

test("the index is never archived, also in other letter case", () => {
  const p = project(FILES);
  const before = sha256(join(p.memory, "MEMORY.md"));
  const rows = plan({ memoryDir: p.memory, names: ["MEMORY.md", "memory.md", "Memory.MD", "a.md"], now: NOW }).rows;
  assert.deepStrictEqual(rows.map((r) => r.ok), [false, false, false, true]);
  run(p, { names: ["MEMORY.md", "memory.md", "a.md"] });
  assert.strictEqual(sha256(join(p.memory, "MEMORY.md")), before);
});

test("a file modified in the last 14 days is skipped, and the limit can be changed", () => {
  const p = project(FILES);
  const t = (NOW - 3 * DAY) / 1000;
  utimesSync(join(p.memory, "b.md"), t, t);
  const r = run(p);
  assert.deepStrictEqual(r.archived, ["a.md", "c.md"]);
  assert.match(r.skipped[0].reason, /modified 3 days ago, less than 14/);
  assert.ok(existsSync(join(p.memory, "b.md")));
  assert.strictEqual(classify(p.memory, "b.md", { now: NOW, minAgeDays: 0 }).ok, true);
  assert.strictEqual(classify(p.memory, "b.md", { now: NOW, minAgeDays: 3 }).ok, true, "3 days old passes a limit of 3");
  assert.strictEqual(classify(p.memory, "b.md", { now: NOW, minAgeDays: 4 }).ok, false);
});

test("a name that is not a plain .md file name is skipped: a path, a parent folder, another type", () => {
  const p = project({ ...FILES, "sub/x.md": body("x") });
  const rows = plan({ memoryDir: p.memory, names: ["sub/x.md", "../memory/a.md", "/etc/passwd.md", "a.txt", "", ".hidden.md", "a.md"], now: NOW }).rows;
  assert.deepStrictEqual(rows.map((r) => r.ok), [false, false, false, false, false, false, true]);
  assert.ok(rows.slice(0, 6).every((r) => r.reason === "not a plain .md file name"));
});

test("a copy that fails removes nothing: every original is there, with no manifest", () => {
  const p = project(FILES);
  const before = tree(p.memory);
  let calls = 0;
  const copyFile = (from, to, flags) => {
    if (++calls === 2) throw Object.assign(new Error("disk full"), { code: "ENOSPC" });
    return writeFileSync(to, readFileSync(from), { flag: "wx" }) ?? flags;
  };
  assert.throws(() => run(p, { deps: { copyFile } }), /the copy of b\.md failed \(ENOSPC\): nothing was moved, the partial archive is in /);
  assert.strictEqual(tree(p.memory), before);
  const dest = join(p.archiveDir, "2026-12-01", readdirSync(join(p.archiveDir, "2026-12-01"))[0]);
  assert.ok(!existsSync(join(dest, "manifest.json")));
});

test("a copy that does not match is found by the check and removes nothing", () => {
  const p = project(FILES);
  const before = tree(p.memory);
  const copyFile = (from, to) => writeFileSync(to, `${readFileSync(from, "utf8")}x`, { flag: "wx" }); // a bad copy
  assert.throws(() => run(p, { deps: { copyFile } }), /the check of the copy failed for a\.md, b\.md, c\.md: nothing was moved/);
  assert.strictEqual(tree(p.memory), before);
});

test("an archive folder that exists is never overwritten", () => {
  const p = project(FILES);
  const first = run(p);
  const sentinel = join(first.dest, "sentinel.md");
  writeFileSync(sentinel, "mine");
  const again = project(FILES);
  const dest = join(again.archiveDir, "2026-12-01", first.dest.split("/").pop());
  mkdirSync(dest, { recursive: true });
  writeFileSync(join(dest, "a.md"), "older archive");
  const before = tree(again.memory);
  assert.throws(() => run(again), /an existing archive is never overwritten/);
  assert.strictEqual(tree(again.memory), before);
  assert.strictEqual(readFileSync(join(dest, "a.md"), "utf8"), "older archive");
});

test("a source that changes during the copy is found, and nothing is removed", () => {
  const p = project(FILES);
  let calls = 0;
  const copyFile = (from, to, flags) => {
    writeFileSync(to, readFileSync(from), { flag: "wx" });
    if (++calls === 3) writeFileSync(join(p.memory, "a.md"), "a session wrote this meanwhile"); // a writer acts after a.md was copied
    return flags;
  };
  assert.throws(() => run(p, { deps: { copyFile } }), /a file changed while it was archived: a\.md: nothing was moved/);
  assert.deepStrictEqual(readdirSync(p.memory).sort(), Object.keys(FILES).sort());
  assert.strictEqual(readFileSync(join(p.memory, "a.md"), "utf8"), "a session wrote this meanwhile");
});

test("a source that changes just before its move stays, and the file moved before it is put back with the same inode: all or nothing", () => {
  const p = project(FILES);
  const hashA = sha256(join(p.memory, "a.md"));
  const inoA = statSync(join(p.memory, "a.md")).ino;
  const beforeMove = (name) => {
    if (name === "b.md") writeFileSync(join(p.memory, "b.md"), "newer content");
  };
  assert.throws(() => run(p, { deps: { beforeMove } }), /b\.md changed after the copy and stays in the memory folder; 1 moved files were put back\. The originals and the copies are in /);
  assert.strictEqual(sha256(join(p.memory, "a.md")), hashA, "a.md was put back with its content");
  assert.strictEqual(statSync(join(p.memory, "a.md")).ino, inoA, "a.md is the same file, not a copy");
  assert.strictEqual(readFileSync(join(p.memory, "b.md"), "utf8"), "newer content");
  assert.ok(existsSync(join(p.memory, "c.md")));
  const dest = join(p.archiveDir, "2026-12-01", readdirSync(join(p.archiveDir, "2026-12-01"))[0]);
  assert.ok(!existsSync(join(dest, "a.md.original")), "the put back leaves no second name");
});

test("a writer that held the file open and writes after the move is found by the check, and the file goes back", () => {
  const p = project(FILES);
  const afterMove = (name, held) => {
    if (name === "a.md") writeFileSync(held, "written through an open handle"); // the same inode, now out of the memory folder
  };
  assert.throws(() => run(p, { deps: { afterMove } }), /a\.md changed after the copy and stays in the memory folder; 0 moved files were put back/);
  assert.strictEqual(readFileSync(join(p.memory, "a.md"), "utf8"), "written through an open handle");
  assert.deepStrictEqual(readdirSync(p.memory).sort(), Object.keys(FILES).sort());
});

test("a session that recreates a name meanwhile loses nothing: its file stays and the newer content is kept in the archive", () => {
  const p = project(FILES);
  const afterMove = (name, held) => {
    if (name !== "b.md") return;
    writeFileSync(join(p.memory, "b.md"), "a new b.md from a session");
    writeFileSync(held, "an older handle wrote here");
  };
  assert.throws(() => run(p, { deps: { afterMove } }), /b\.md changed after the copy and could not be put back \(EEXIST\), the newer content is in .*b\.md\.original; 1 moved files were put back/);
  assert.strictEqual(readFileSync(join(p.memory, "b.md"), "utf8"), "a new b.md from a session");
  assert.ok(existsSync(join(p.memory, "a.md")), "the file moved before was put back");
});

test("a move that fails puts every moved file back, with the same inode", () => {
  const p = project(FILES);
  const before = Object.fromEntries(PINNED.map((f) => [f, [sha256(join(p.memory, f)), statSync(join(p.memory, f)).ino]]));
  let calls = 0;
  const rename = (from, to) => {
    if (++calls === 2) throw Object.assign(new Error("busy"), { code: "EBUSY" });
    return renameSync(from, to);
  };
  assert.throws(() => run(p, { deps: { rename } }), /the move of b\.md failed \(EBUSY\); 1 moved files were put back\. The originals and the copies are in /);
  for (const f of PINNED) {
    assert.strictEqual(sha256(join(p.memory, f)), before[f][0], `${f} is back`);
    assert.strictEqual(statSync(join(p.memory, f)).ino, before[f][1], `${f} is the same file`);
  }
});

test("a file that cannot be put back is named, and the others are put back", () => {
  const p = project(FILES);
  let calls = 0;
  const rename = (from, to) => {
    if (++calls === 3) throw Object.assign(new Error("busy"), { code: "EBUSY" });
    return renameSync(from, to);
  };
  const afterMove = (name) => {
    if (name === "a.md") writeFileSync(join(p.memory, "a.md"), "a new a.md from a session");
  };
  assert.throws(() => run(p, { deps: { rename, afterMove } }), /the move of c\.md failed \(EBUSY\); these files could not be put back: a\.md \(EEXIST\)\. The originals and the copies are in /);
  assert.strictEqual(readFileSync(join(p.memory, "a.md"), "utf8"), "a new a.md from a session", "the session file is never overwritten");
  assert.ok(existsSync(join(p.memory, "b.md")) && existsSync(join(p.memory, "c.md")));
  const dest = join(p.archiveDir, "2026-12-01", readdirSync(join(p.archiveDir, "2026-12-01"))[0]);
  assert.ok(existsSync(join(dest, "a.md.original")), "the original of a.md is still in the archive");
});

test("a write through a handle that was open before the move is kept in the archive, and a restore reports it", () => {
  const p = project(FILES);
  const hashB = sha256(join(p.memory, "b.md"));
  const r = run(p);
  writeFileSync(join(r.dest, "b.md.original"), "a late write through an old handle"); // after the check: the same inode as the old b.md
  const dry = restore({ manifestPath: r.manifestPath, memoryDir: p.memory });
  assert.deepStrictEqual(dry.rows.map((x) => x.late), [false, true, false]);
  assert.ok(dry.rows.every((x) => x.ok), "a late write does not block the restore");
  restore({ manifestPath: r.manifestPath, memoryDir: p.memory, dryRun: false });
  assert.strictEqual(sha256(join(p.memory, "b.md")), hashB, "the restore brings back the archived copy");
  assert.strictEqual(readFileSync(join(r.dest, "b.md.original"), "utf8"), "a late write through an old handle", "the late write is not lost");
  const cliOut = [];
  main(["restore", "--manifest", r.manifestPath, "--memory-dir", p.memory], (l) => cliOut.push(l));
  assert.match(cliOut.join("\n"), /WARN {3}b\.md {2}b\.md\.original differs from the archived copy: a write came after the move/);
});

test("the plan hash ties the confirm to the plan: a changed file or index, or a wrong hash, moves nothing", () => {
  const p = project(FILES);
  const hash = plan({ memoryDir: p.memory, names: PINNED, now: NOW }).hash;
  assert.match(hash, /^[0-9a-f]{16}$/);
  const before = tree(p.root);
  assert.throws(() => run(p, { expectHash: "0".repeat(16) }), /the plan changed since the owner confirmed it .*: nothing was copied or moved/);
  assert.strictEqual(tree(p.root), before);
  writeFileSync(join(p.memory, "c.md"), "edited after the plan"); // the mtime moves to now: the file is also too recent
  const t = (NOW - 40 * DAY) / 1000;
  utimesSync(join(p.memory, "c.md"), t, t);
  assert.notStrictEqual(plan({ memoryDir: p.memory, names: PINNED, now: NOW }).hash, hash, "a changed file changes the hash");
  writeFileSync(join(p.memory, "c.md"), FILES["c.md"]);
  utimesSync(join(p.memory, "c.md"), t, t);
  assert.strictEqual(plan({ memoryDir: p.memory, names: PINNED, now: NOW }).hash, hash, "the same files give the same hash");
  writeFileSync(join(p.memory, "MEMORY.md"), "# a new index\n");
  assert.notStrictEqual(plan({ memoryDir: p.memory, names: PINNED, now: NOW }).hash, hash, "a changed index changes the hash");
  writeFileSync(join(p.memory, "MEMORY.md"), FILES["MEMORY.md"]);
  writeFileSync(join(p.memory, "keep.md"), "a memory that stays was edited");
  assert.notStrictEqual(plan({ memoryDir: p.memory, names: PINNED, now: NOW }).hash, hash, "an edited memory that stays changes the hash");
  writeFileSync(join(p.memory, "keep.md"), FILES["keep.md"]);
  writeFileSync(join(p.memory, "brand-new.md"), body("new"));
  assert.notStrictEqual(plan({ memoryDir: p.memory, names: PINNED, now: NOW }).hash, hash, "a new memory changes the hash");
  rmSync(join(p.memory, "brand-new.md"));
  const touched = (NOW - 1 * DAY) / 1000;
  utimesSync(join(p.memory, "b.md"), touched, touched);
  assert.notStrictEqual(plan({ memoryDir: p.memory, names: PINNED, now: NOW }).hash, hash, "a file that no longer qualifies changes the hash");
  utimesSync(join(p.memory, "b.md"), t, t);
  utimesSync(join(p.memory, "keep.md"), t, t);
  assert.deepStrictEqual(run(p, { expectHash: hash }).archived, PINNED);
});

test("nothing to archive is an error, and the archive folder is not created", () => {
  const p = project(FILES);
  assert.throws(() => run(p, { names: ["gone.md", "MEMORY.md"] }), /nothing to archive: all 2 names were skipped/);
  assert.deepStrictEqual(readdirSync(p.archiveDir), []);
});

test("a folder that is a link, or an archive folder inside the memory folder, is refused", () => {
  const p = project(FILES);
  const link = join(p.root, "memory-link");
  symlinkSync(p.memory, link);
  assert.throws(() => plan({ memoryDir: link, names: PINNED, now: NOW }), /must be a real folder, not a link or a file/);
  const before = tree(p.memory);
  assert.throws(() => run(p, { archiveDir: join(p.memory, "archive") }), /is inside the memory folder/);
  assert.strictEqual(tree(p.memory), before, "nothing was created inside the memory folder");
  const linkedArchive = join(p.root, "archive-link");
  symlinkSync(p.archiveDir, linkedArchive);
  assert.throws(() => run(p, { archiveDir: linkedArchive }), /must be a real folder/);
  assert.deepStrictEqual(readdirSync(p.archiveDir), [], "nothing was created behind the link");
  assert.ok(existsSync(join(p.memory, "a.md")));
});

test("an archive folder inside the memory folder is found also through a link in its path, before anything is created", () => {
  const p = project(FILES);
  const rootLink = join(p.root, "root-link");
  symlinkSync(p.root, rootLink);
  const before = tree(p.memory);
  assert.throws(() => run(p, { archiveDir: join(rootLink, "memory", "arch") }), /is inside the memory folder/);
  assert.strictEqual(tree(p.memory), before, "nothing was created inside the memory folder");
});

test("a kill in the middle of the moves is recovered by restore, because the manifest exists before the first move", () => {
  const p = project(FILES);
  const before = Object.fromEntries(PINNED.map((f) => [f, sha256(join(p.memory, f))]));
  const r = run(p);
  renameSync(join(r.dest, "b.md.original"), join(p.memory, "b.md")); // the state of a kill after the move of a.md and before the move of b.md
  const dry = restore({ manifestPath: r.manifestPath, memoryDir: p.memory });
  assert.deepStrictEqual(dry.rows.map((x) => [x.ok, x.already === true]), [[true, false], [true, true], [true, false]]);
  const out = restore({ manifestPath: r.manifestPath, memoryDir: p.memory, dryRun: false });
  assert.deepStrictEqual(out.restored, ["a.md", "c.md"]);
  for (const f of PINNED) assert.strictEqual(sha256(join(p.memory, f)), before[f], `${f} is back as it was`);
});

test("names that repeat are archived once", () => {
  const p = project(FILES);
  assert.deepStrictEqual(run(p, { names: ["a.md", "a.md", "b.md"] }).archived, ["a.md", "b.md"]);
});

test("restore brings every file back with the same SHA-256 and the same modification time", () => {
  const p = project(FILES);
  const before = Object.fromEntries(PINNED.map((f) => [f, [sha256(join(p.memory, f)), statSync(join(p.memory, f)).mtimeMs]]));
  const r = run(p);
  const dry = restore({ manifestPath: r.manifestPath, memoryDir: p.memory });
  assert.deepStrictEqual(dry.rows.map((x) => x.ok), [true, true, true]);
  assert.ok(!existsSync(join(p.memory, "a.md")), "a dry run restores nothing");
  const out = restore({ manifestPath: r.manifestPath, memoryDir: p.memory, dryRun: false });
  assert.deepStrictEqual(out.restored, PINNED);
  for (const f of PINNED) {
    assert.strictEqual(sha256(join(p.memory, f)), before[f][0]);
    assert.ok(Math.abs(statSync(join(p.memory, f)).mtimeMs - before[f][1]) < 2, "the modification time is kept");
    assert.ok(existsSync(join(r.dest, f)), "the archive keeps its copy");
  }
});

test("restore refuses to overwrite a memory that was recreated with other content, and restores nothing", () => {
  const p = project(FILES);
  const r = run(p);
  writeFileSync(join(p.memory, "b.md"), "recreated by a session");
  const dry = restore({ manifestPath: r.manifestPath, memoryDir: p.memory });
  assert.deepStrictEqual(dry.rows.map((x) => x.ok), [true, false, true]);
  assert.match(dry.rows[1].reason, /exists and is different, it is never overwritten/);
  assert.throws(() => restore({ manifestPath: r.manifestPath, memoryDir: p.memory, dryRun: false }), /nothing was restored: b\.md \(/);
  assert.ok(!existsSync(join(p.memory, "a.md")) && !existsSync(join(p.memory, "c.md")));
  assert.strictEqual(readFileSync(join(p.memory, "b.md"), "utf8"), "recreated by a session");
});

test("restore is idempotent: an identical file is already restored, so a second run finishes a partial one", () => {
  const p = project(FILES);
  const r = run(p);
  let calls = 0;
  const copyFile = (...args) => {
    if (++calls === 2) throw Object.assign(new Error("io"), { code: "EIO" });
    return writeFileSync(args[1], readFileSync(args[0]), { flag: "wx" });
  };
  assert.throws(() => restore({ manifestPath: r.manifestPath, memoryDir: p.memory, dryRun: false, deps: { copyFile } }), /the restore of b\.md failed \(EIO\) after 1 files; the archive is untouched/);
  const out = restore({ manifestPath: r.manifestPath, memoryDir: p.memory, dryRun: false });
  assert.deepStrictEqual(out.restored, ["b.md", "c.md"]);
  assert.strictEqual(out.rows[0].already, true);
});

test("restore finds an archived copy that changed, or is gone", () => {
  const p = project(FILES);
  const r = run(p);
  writeFileSync(join(r.dest, "a.md"), "tampered");
  rmSync(join(r.dest, "c.md"));
  const dry = restore({ manifestPath: r.manifestPath, memoryDir: p.memory });
  assert.deepStrictEqual(dry.rows.map((x) => x.ok), [false, true, false]);
  assert.match(dry.rows[0].reason, /does not match the manifest/);
  assert.match(dry.rows[2].reason, /cannot be read \(ENOENT\)/);
  assert.throws(() => restore({ manifestPath: r.manifestPath, memoryDir: p.memory, dryRun: false }), /nothing was restored/);
});

test("a manifest is data: a bad one is refused before anything is read from it", () => {
  const p = project(FILES);
  const bad = (m) => {
    const path = join(p.root, "m.json");
    writeFileSync(path, typeof m === "string" ? m : JSON.stringify(m));
    return () => restore({ manifestPath: path, memoryDir: p.memory });
  };
  const sha = "a".repeat(64);
  assert.throws(bad("not json"), /not valid JSON/);
  assert.throws(bad({ version: 2, files: [] }), /no version 1 file list/);
  assert.throws(bad({ version: 1, files: [{ name: "../evil.md", size: 1, mtimeMs: 1, sha256: sha }] }), /bad entry: "\.\.\/evil\.md"/);
  assert.throws(bad({ version: 1, files: [{ name: "MEMORY.md", size: 1, mtimeMs: 1, sha256: sha }] }), /bad entry: "MEMORY\.md"/);
  assert.throws(bad({ version: 1, files: [{ name: "a.md", size: 1, mtimeMs: 1, sha256: "zz" }] }), /bad entry: "a\.md"/);
});

test("the plan is read only and its report says what will move", () => {
  const p = project(FILES);
  const before = tree(p.root);
  const lines = formatPlan(plan({ memoryDir: p.memory, names: [...PINNED, "gone.md"], now: NOW }));
  assert.strictEqual(tree(p.root), before);
  assert.match(lines[0], /^ {2}ok {4}a\.md {2}\d+ bytes {2}40 days {2}sha [0-9a-f]{8}$/);
  assert.strictEqual(lines.at(-3), "  skip  gone.md  missing");
  assert.match(lines.at(-2), /^PLAN: 3 to archive \(\d+ bytes\), 1 skipped$/);
  assert.match(lines.at(-1), /^PLAN HASH: [0-9a-f]{16}$/);
});

test("the command line: plan and a dry run move nothing, and --confirm archives and prints the restore command", () => {
  const p = project(FILES);
  const names = PINNED.join(",");
  const plan1 = cli(p, ["plan", "--memory-dir", p.memory, "--names", names, "--min-age-days", "0"]);
  assert.strictEqual(plan1.code, 0);
  assert.match(plan1.out, /PLAN: 3 to archive/);
  const hash = /PLAN HASH: ([0-9a-f]{16})/.exec(plan1.out)[1];
  const dry = cli(p, ["archive", "--memory-dir", p.memory, "--archive-dir", p.archiveDir, "--names", names]);
  assert.strictEqual(dry.code, 0);
  assert.match(dry.out, /DRY RUN: nothing was copied or moved/);
  assert.ok(existsSync(join(p.memory, "a.md")));
  const noHash = cli(p, ["archive", "--memory-dir", p.memory, "--archive-dir", p.archiveDir, "--names", names, "--confirm"]);
  assert.strictEqual(noHash.code, 2, "--confirm needs the plan hash");
  assert.match(noHash.err, /--plan-hash is required for archive/);
  const wrong = cli(p, ["archive", "--memory-dir", p.memory, "--archive-dir", p.archiveDir, "--names", names, "--confirm", "--plan-hash", "f".repeat(16)]);
  assert.strictEqual(wrong.code, 2);
  assert.ok(existsSync(join(p.memory, "a.md")));
  const real = cli(p, ["archive", "--memory-dir", p.memory, "--archive-dir", p.archiveDir, "--names", names, "--confirm", "--plan-hash", hash]);
  assert.strictEqual(real.code, 0, real.err);
  assert.match(real.out, /ARCHIVED 3 files to /);
  const restoreLine = real.out.split("\n").find((l) => l.startsWith("RESTORE: "));
  assert.match(restoreLine, /restore --manifest .*manifest\.json --memory-dir .* --confirm/);
  const manifest = /--manifest (\S+)/.exec(restoreLine)[1];
  const dryRestore = cli(p, ["restore", "--manifest", manifest, "--memory-dir", p.memory]);
  assert.strictEqual(dryRestore.code, 0);
  assert.match(dryRestore.out, /DRY RUN: 3 would restore, 0 blocked/);
  const done = cli(p, ["restore", "--manifest", manifest, "--memory-dir", p.memory, "--confirm"]);
  assert.match(done.out, /RESTORED 3 files/);
  assert.ok(existsSync(join(p.memory, "a.md")));
});

test("the command line refuses a bad call with exit code 2 and a message", () => {
  const p = project(FILES);
  for (const args of [["plan"], ["plan", "--memory-dir", p.memory], ["plan", "--bogus", "x"], ["archive", "--memory-dir", p.memory, "--names", "a.md", "--confirm", "--plan-hash", "x"], ["frobnicate"], ["plan", "--memory-dir", p.memory, "--names", "a.md", "--min-age-days", "-1"], ["restore", "--manifest", join(p.root, "nope.json"), "--memory-dir", p.memory]]) {
    const r = cli(p, args);
    assert.strictEqual(r.code, 2, `${args.join(" ")}: ${r.out}`);
    assert.match(r.err, /^memory-archive: /);
  }
  assert.ok(existsSync(join(p.memory, "a.md")));
});


finish();
