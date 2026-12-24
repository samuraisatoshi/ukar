// scripts/memory-archive.testkit.js — CD-MEMORY-ARCHIVE-D1: the helpers that the tests of memory-archive.mjs share.
// Every helper works on a throwaway folder in the system temp folder, never on a real memory folder.
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { lstatSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, utimesSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { archive, sha256 } from "./memory-archive.mjs";

export const TOOL = join(dirname(fileURLToPath(import.meta.url)), "memory-archive.mjs");
export const DAY = 86_400_000;
export const NOW = Date.UTC(2026, 11, 1, 12, 0, 0);
const made = [];
let n = 0;

export function test(name, fn) {
  try {
    fn();
    n++;
  } catch (e) {
    process.stderr.write(`FAIL: ${name}\n${e.stack}\n`);
    process.exitCode = 1;
  }
}

/** A project folder with a memory folder (the files, old by default) and an empty archive folder. */
export function project(files, { ageDays = 40 } = {}) {
  const root = mkdtempSync(join(tmpdir(), "mem-archive-"));
  made.push(root);
  const memory = join(root, "memory");
  const archiveDir = join(root, "memory-archive");
  mkdirSync(memory);
  mkdirSync(archiveDir);
  for (const [name, text] of Object.entries(files)) {
    mkdirSync(dirname(join(memory, name)), { recursive: true });
    writeFileSync(join(memory, name), text);
    const t = (NOW - ageDays * DAY) / 1000;
    utimesSync(join(memory, name), t, t);
  }
  return { root, memory, archiveDir };
}

export const body = (s) => `---\nname: ${s}\ndescription: ${s} d\nmetadata:\n  type: reference\n---\ntext of ${s}\n`;
export const FILES = { "a.md": body("a"), "b.md": body("b"), "c.md": body("c"), "MEMORY.md": "# index\n- a.md — a\n- b.md — b\n- c.md — c\n- keep.md — k\n- other.md — o\n", "keep.md": body("keep"), "other.md": body("other") };
export const PINNED = ["a.md", "b.md", "c.md"];

export function tree(root) {
  const h = createHash("sha256");
  const walk = (d) => {
    for (const name of readdirSync(d).sort()) {
      const path = join(d, name);
      const st = lstatSync(path);
      h.update(`${path.slice(root.length)}|${st.isSymbolicLink() ? "link" : st.isDirectory() ? "dir" : st.size}\n`);
      if (st.isDirectory()) walk(path);
      else if (st.isFile()) h.update(readFileSync(path));
    }
  };
  walk(root);
  return h.digest("hex");
}

export const run = (p, extra) => archive({ memoryDir: p.memory, archiveDir: p.archiveDir, names: PINNED, now: NOW, ...extra });


export function cli(p, args) {
  const res = spawnSync(process.execPath, [TOOL, ...args], { encoding: "utf8", timeout: 20000 });
  return { code: res.status, out: res.stdout, err: res.stderr };
}


/** A memory folder with an index that "the rebuild wrote" and a backup of the old index in the archive folder. */
export function withBackup() {
  const p = project(FILES);
  const day = join(p.archiveDir, "2026-12-01");
  mkdirSync(day);
  const backup = join(day, "MEMORY-145722.md");
  writeFileSync(backup, "# the old index\n- a.md — a\n");
  writeFileSync(join(p.memory, "MEMORY.md"), "# the new index\n");
  return { ...p, backup, wrote: sha256(join(p.memory, "MEMORY.md")), old: sha256(backup) };
}


/** Remove the throwaway folders and print the count. Call it last. */
export function finish() {
  for (const d of made) rmSync(d, { recursive: true, force: true });
  process.stdout.write(`${n} tests passed\n`);
}
