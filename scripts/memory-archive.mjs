// scripts/memory-archive.mjs — CD-MEMORY-ARCHIVE-D1: move named memory files to an archive folder, with a verified copy.
// Modes: plan (read only), archive (copy, check, then move the originals out), restore (copy back from a manifest), stage, check-state and rollback-index.
// An original leaves the memory folder only after every copy is checked by SHA-256 and size. Nothing in the archive is ever overwritten.
// The move of an original is a rename into the archive folder, as <name>.original, and the tool never deletes it. A writer that held the file
// open before the move still writes into that file, so nothing is lost, and a later restore reports it.
// On any abort after a move, the files already moved are put back by a link, with the same inode: the end state is all moved or none moved.
// The memory folder, the archive folder and the list of names are inputs. The tool reads no environment variable.
import { createHash } from "node:crypto";
import { constants, copyFileSync, linkSync, lstatSync, mkdirSync, readdirSync, readFileSync, realpathSync, renameSync, unlinkSync, utimesSync, writeFileSync } from "node:fs";
import { basename, dirname, join, resolve, sep } from "node:path";
import { pathToFileURL } from "node:url";

export const MIN_AGE_DAYS = 14;
const DAY_MS = 86_400_000;
const NAME = /^[A-Za-z0-9][A-Za-z0-9._-]*\.md$/;
const SHA = /^[0-9a-f]{64}$/;
const EXCL = constants.COPYFILE_EXCL;

export function sha256(path) {
  return createHash("sha256").update(readFileSync(path)).digest("hex");
}

const never = (name) => name.toLowerCase() === "memory.md"; // the index, also on a file system that ignores case

/** Judge one name. Reads only metadata, and the bytes of an accepted file for its hash. */
export function classify(memoryDir, name, { now = Date.now(), minAgeDays = MIN_AGE_DAYS } = {}) {
  const row = { name, ok: false, reason: "", size: 0, sha256: "", mtimeMs: 0, ageDays: 0 };
  if (!NAME.test(name)) return { ...row, reason: "not a plain .md file name" };
  if (never(name)) return { ...row, reason: "the index is never archived" };
  let st;
  try {
    st = lstatSync(join(memoryDir, name));
  } catch (e) {
    return { ...row, reason: e.code === "ENOENT" ? "missing" : `cannot read it (${e.code})` };
  }
  if (st.isSymbolicLink()) return { ...row, reason: "a symbolic link" };
  if (!st.isFile()) return { ...row, reason: "not a regular file" };
  const ageDays = Math.floor((now - st.mtimeMs) / DAY_MS);
  if (ageDays < minAgeDays) return { ...row, reason: `modified ${ageDays} days ago, less than ${minAgeDays}`, ageDays };
  return { ...row, ok: true, size: st.size, mtimeMs: st.mtimeMs, ageDays, sha256: sha256(join(memoryDir, name)) };
}

const lstatOrNull = (path) => {
  try {
    return lstatSync(path);
  } catch {
    return null; // missing, or not readable: the next check says which
  }
};

/** The real path of a path, also when its last parts do not exist yet: it follows the links of the part that exists. */
function resolveReal(path) {
  const rest = [];
  let cur = resolve(path);
  while (!lstatOrNull(cur)) {
    rest.unshift(basename(cur));
    cur = dirname(cur);
  }
  return join(realpathSync(cur), ...rest);
}

function realFolder(path, what) {
  let st;
  try {
    st = lstatSync(path);
  } catch (e) {
    throw new Error(`${what} ${path} cannot be read (${e.code})`);
  }
  if (st.isSymbolicLink() || !st.isDirectory()) throw new Error(`${what} ${path} must be a real folder, not a link or a file`);
  return realpathSync(path);
}

/** Name, size and SHA-256 of every plain .md file of the folder, the index included. */
export function folderState(memoryDir) {
  const out = [];
  for (const name of readdirSync(memoryDir).sort()) {
    if (!name.endsWith(".md")) continue;
    const st = lstatSync(join(memoryDir, name));
    if (st.isFile() && !st.isSymbolicLink()) out.push([name, st.size, sha256(join(memoryDir, name))]);
  }
  return out;
}

/**
 * A short hash of what the owner confirms: the names that would move, and every .md file of the folder with its hash.
 * A new memory, an edited memory, a new index or a file that no longer qualifies all make it differ.
 */
export function planHash(accepted, state) {
  const text = JSON.stringify({ accepted: accepted.map((r) => r.name), files: state });
  return createHash("sha256").update(text).digest("hex").slice(0, 16);
}

/** A short hash of a folder state, without the named files: what the folder must be after those files moved out. */
export function stateHash(state, leaving = []) {
  return createHash("sha256").update(JSON.stringify(state.filter(([name]) => !leaving.includes(name)))).digest("hex").slice(0, 16);
}

/** Read only. Every name gets a verdict. */
export function plan({ memoryDir, names, now, minAgeDays }) {
  realFolder(memoryDir, "the memory folder");
  const rows = [...new Set(names)].map((n) => classify(memoryDir, n, { now, minAgeDays }));
  const p = { rows, ok: rows.filter((r) => r.ok), skipped: rows.filter((r) => !r.ok) };
  const state = folderState(memoryDir);
  return { ...p, state, hash: planHash(p.ok, state) };
}

export function formatPlan(p) {
  const out = p.rows.map((r) => (r.ok
    ? `  ok    ${r.name}  ${r.size} bytes  ${r.ageDays} days  sha ${r.sha256.slice(0, 8)}`
    : `  skip  ${r.name}  ${r.reason}`));
  const bytes = p.ok.reduce((s, r) => s + r.size, 0);
  out.push(`PLAN: ${p.ok.length} to archive (${bytes} bytes), ${p.skipped.length} skipped`);
  out.push(`PLAN HASH: ${p.hash}`);
  return out;
}

const two = (n) => String(n).padStart(2, "0");
function stamp(now) {
  const d = new Date(now);
  return { day: `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`, time: `${two(d.getHours())}${two(d.getMinutes())}${two(d.getSeconds())}` };
}

const HELD = ".original";

/** Put the moved files back, one by one, with a link: it never overwrites a name that a session created meanwhile. */
function putBack(names, memoryDir, dest) {
  const failed = [];
  for (const name of names) {
    const held = join(dest, `${name}${HELD}`);
    try {
      linkSync(held, join(memoryDir, name));
      unlinkSync(held); // the file lives on under its own name, with the same inode, so nothing is lost
    } catch (e) {
      failed.push(`${name} (${e.code ?? e.message})`);
    }
  }
  return failed;
}

/**
 * Copy every accepted file, check every copy, write the manifest, and only then move the originals out.
 * A failure before the first move leaves every original in place. A failure after it puts the moved files back.
 * The deps seam lets a test inject a failure or act as a writer.
 */
export function archive({ memoryDir, archiveDir, names, now = Date.now(), minAgeDays, expectHash, deps = {} }) {
  const copy = deps.copyFile ?? copyFileSync;
  const p = plan({ memoryDir, names, now, minAgeDays });
  if (expectHash !== undefined && p.hash !== expectHash) {
    throw new Error(`the plan changed since the owner confirmed it (plan hash ${p.hash}, expected ${expectHash}): nothing was copied or moved`);
  }
  if (p.ok.length === 0) throw new Error(`nothing to archive: all ${p.rows.length} names were skipped`);
  const realMemory = realFolder(memoryDir, "the memory folder");
  if (`${resolveReal(archiveDir)}${sep}`.startsWith(`${realMemory}${sep}`)) throw new Error(`the archive folder ${archiveDir} is inside the memory folder`);
  if (lstatOrNull(archiveDir)) realFolder(archiveDir, "the archive folder"); // refuse a link before anything is written
  const parent = join(archiveDir, stamp(now).day);
  mkdirSync(parent, { recursive: true });
  realFolder(archiveDir, "the archive folder");
  const dest = join(parent, `topics-${stamp(now).time}`);
  try {
    mkdirSync(dest); // not recursive: an existing folder is an error, so an archive is never overwritten
  } catch (e) {
    throw new Error(`cannot create the archive folder ${dest} (${e.code}): an existing archive is never overwritten`);
  }
  for (const r of p.ok) {
    const to = join(dest, r.name);
    try {
      copy(join(memoryDir, r.name), to, EXCL);
      utimesSync(to, r.mtimeMs / 1000, r.mtimeMs / 1000);
    } catch (e) {
      throw new Error(`the copy of ${r.name} failed (${e.code ?? e.message}): nothing was moved, the partial archive is in ${dest}`);
    }
  }
  const bad = p.ok.filter((r) => {
    try {
      return lstatSync(join(dest, r.name)).size !== r.size || sha256(join(dest, r.name)) !== r.sha256;
    } catch {
      return true;
    }
  });
  if (bad.length > 0) throw new Error(`the check of the copy failed for ${bad.map((r) => r.name).join(", ")}: nothing was moved, the partial archive is in ${dest}`);
  const files = p.ok.map(({ name, size, mtimeMs, sha256: sha }) => ({ name, size, mtimeMs, sha256: sha }));
  const manifestPath = join(dest, "manifest.json");
  const stateAfter = stateHash(p.state, p.ok.map((r) => r.name)); // what the folder must be once these files are out
  const text = `${JSON.stringify({ version: 1, createdAt: new Date(now).toISOString(), memoryDir, stateAfter, files }, null, 2)}\n`;
  writeFileSync(manifestPath, text, { flag: "wx", mode: 0o600 });
  if (readFileSync(manifestPath, "utf8") !== text) throw new Error(`the manifest ${manifestPath} was not written as it was built: nothing was moved`);
  const changed = p.ok.filter((r) => sha256(join(memoryDir, r.name)) !== r.sha256);
  if (changed.length > 0) throw new Error(`a file changed while it was archived: ${changed.map((r) => r.name).join(", ")}: nothing was moved, the archive is in ${dest}`);
  return moveOut({ p, memoryDir, dest, manifestPath, deps });
}

/** Move each original into the archive folder by rename and check the hash of what was moved. The moved file is kept, never deleted. */
function moveOut({ p, memoryDir, dest, manifestPath, deps }) {
  const rename = deps.rename ?? renameSync;
  const moved = [];
  const abort = (reason) => {
    const failed = putBack(moved, memoryDir, dest);
    const tail = failed.length > 0 ? `; these files could not be put back: ${failed.join(", ")}` : `; ${moved.length} moved files were put back`;
    throw new Error(`${reason}${tail}. The originals and the copies are in ${dest}`);
  };
  for (const r of p.ok) {
    const from = join(memoryDir, r.name);
    const held = join(dest, `${r.name}${HELD}`);
    deps.beforeMove?.(r.name); // a seam for a test: a writer acts before the move
    try {
      rename(from, held); // atomic: a later writer creates a new file and loses nothing
    } catch (e) {
      abort(`the move of ${r.name} failed (${e.code ?? e.message})`);
    }
    deps.afterMove?.(r.name, held); // a seam for a test: a writer that held the file open acts after the move
    if (sha256(held) !== r.sha256) {
      try {
        linkSync(held, from); // put it back without overwriting a file that a session created at that name
        unlinkSync(held);
      } catch (e) {
        abort(`${r.name} changed after the copy and could not be put back (${e.code ?? e.message}), the newer content is in ${held}`);
      }
      abort(`${r.name} changed after the copy and stays in the memory folder`);
    }
    moved.push(r.name);
  }
  return { dest, manifestPath, archived: moved, skipped: p.skipped };
}

function parseManifest(text) {
  let m;
  try {
    m = JSON.parse(text);
  } catch {
    throw new Error("the manifest is not valid JSON");
  }
  if (m?.version !== 1 || !Array.isArray(m.files) || m.files.length === 0) throw new Error("the manifest has no version 1 file list");
  if (m.stateAfter !== undefined && !/^[0-9a-f]{16}$/.test(m.stateAfter)) throw new Error("the manifest has a bad stateAfter");
  for (const f of m.files) {
    if (!NAME.test(f?.name ?? "") || never(f.name) || !SHA.test(f.sha256 ?? "") || !Number.isInteger(f.size) || typeof f.mtimeMs !== "number") {
      throw new Error(`the manifest has a bad entry: ${JSON.stringify(f?.name ?? null)}`);
    }
  }
  return m;
}

/** All or nothing: a file that cannot be restored stops the whole restore. A dry run only reports. */
export function restore({ manifestPath, memoryDir, dryRun = true, deps = {} }) {
  const copy = deps.copyFile ?? copyFileSync;
  const m = parseManifest(readFileSync(manifestPath, "utf8"));
  realFolder(memoryDir, "the memory folder");
  const from = dirname(manifestPath);
  const rows = m.files.map((f) => {
    const row = { ...f, ok: false, reason: "" };
    try {
      const st = lstatSync(join(from, f.name));
      if (!st.isFile() || st.isSymbolicLink()) return { ...row, reason: "the archived copy is not a regular file" };
      if (st.size !== f.size || sha256(join(from, f.name)) !== f.sha256) return { ...row, reason: "the archived copy does not match the manifest" };
    } catch (e) {
      return { ...row, reason: `the archived copy cannot be read (${e.code})` };
    }
    try {
      row.late = sha256(join(from, `${f.name}${HELD}`)) !== f.sha256; // the held original has a write that came after the move
    } catch {
      /* no held original: there is nothing to compare */
    }
    try {
      const st = lstatSync(join(memoryDir, f.name));
      if (st.isFile() && !st.isSymbolicLink() && st.size === f.size && sha256(join(memoryDir, f.name)) === f.sha256) return { ...row, ok: true, already: true };
      return { ...row, reason: "a memory with this name exists and is different, it is never overwritten" };
    } catch (e) {
      if (e.code !== "ENOENT") return { ...row, reason: `the target cannot be read (${e.code})` };
    }
    return { ...row, ok: true };
  });
  const blocked = rows.filter((r) => !r.ok);
  if (dryRun) return { rows, restored: [] };
  if (blocked.length > 0) throw new Error(`nothing was restored: ${blocked.map((r) => `${r.name} (${r.reason})`).join("; ")}`);
  const restored = [];
  for (const r of rows.filter((x) => !x.already)) {
    const to = join(memoryDir, r.name);
    try {
      copy(join(from, r.name), to, EXCL);
      utimesSync(to, r.mtimeMs / 1000, r.mtimeMs / 1000);
      if (sha256(to) !== r.sha256) throw new Error("hash mismatch");
    } catch (e) {
      throw new Error(`the restore of ${r.name} failed (${e.code ?? e.message}) after ${restored.length} files; the archive is untouched`);
    }
    restored.push(r.name);
  }
  return { rows, restored };
}

/** Does the memory folder still match what it must be after the archive? A new or edited memory makes it differ. */
export function checkState({ manifestPath, memoryDir }) {
  const m = parseManifest(readFileSync(manifestPath, "utf8"));
  if (m.stateAfter === undefined) throw new Error("the manifest has no stateAfter: it was not made by this version of the tool");
  realFolder(memoryDir, "the memory folder");
  const now = stateHash(folderState(memoryDir));
  return { ok: now === m.stateAfter, now, expected: m.stateAfter };
}

/**
 * A copy of the memory folder as it would be after the archive: every .md file except the accepted ones, with the index.
 * The runbook runs the index rebuild on it in dry run, so the gates are tried before any file moves. It writes only to the stage folder.
 */
export function stage({ memoryDir, stageDir, names, now, minAgeDays }) {
  const p = plan({ memoryDir, names, now, minAgeDays });
  const realMemory = realFolder(memoryDir, "the memory folder");
  const realStage = realFolder(stageDir, "the stage folder");
  if (readdirSync(stageDir).length > 0) throw new Error(`the stage folder ${stageDir} must be empty`);
  if (`${realStage}${sep}`.startsWith(`${realMemory}${sep}`) || `${realMemory}${sep}`.startsWith(`${realStage}${sep}`)) {
    throw new Error("the stage folder and the memory folder must not contain each other");
  }
  const leaving = new Set(p.ok.map((r) => r.name));
  let copied = 0;
  for (const name of readdirSync(memoryDir).sort()) {
    const st = lstatSync(join(memoryDir, name));
    if (!name.endsWith(".md") || !st.isFile() || st.isSymbolicLink() || leaving.has(name)) continue;
    copyFileSync(join(memoryDir, name), join(stageDir, name), EXCL);
    utimesSync(join(stageDir, name), st.mtimeMs / 1000, st.mtimeMs / 1000);
    copied++;
  }
  return { copied, leaving: leaving.size, skipped: p.skipped };
}

const BACKUP = /^MEMORY-\d{6}\.md$/;

/**
 * Put the backup of the old index back, but only if the index is still the one that the rebuild wrote.
 * A session or a later rebuild that changed the index meanwhile is never overwritten. A dry run only reports.
 */
export function rollbackIndex({ memoryDir, backup, expectSha, dryRun = true, deps = {} }) {
  const copy = deps.copyFile ?? copyFileSync;
  realFolder(memoryDir, "the memory folder");
  if (!BACKUP.test(basename(backup))) throw new Error(`${basename(backup)} is not a backup of the index (MEMORY-<time>.md)`);
  if (!SHA.test(expectSha ?? "")) throw new Error("--expect-sha must be the 64 hex characters of the SHA-256 of the index that the rebuild wrote");
  const st = lstatSync(backup);
  if (!st.isFile() || st.isSymbolicLink()) throw new Error(`the backup ${backup} is not a regular file`);
  const index = join(memoryDir, "MEMORY.md");
  const now = sha256(index);
  if (now !== expectSha) return { ok: false, applied: false, reason: `the index changed since the rebuild wrote it (sha ${now.slice(0, 8)}, expected ${expectSha.slice(0, 8)}): it is not overwritten` };
  if (dryRun) return { ok: true, applied: false, reason: "" };
  const temp = join(memoryDir, `MEMORY.md.rollback-${process.pid}`);
  copy(backup, temp, EXCL);
  if (sha256(temp) !== sha256(backup)) throw new Error(`the copy of the backup does not match it: the index is unchanged (${temp} was left)`);
  renameSync(temp, index);
  return { ok: true, applied: true, reason: "" };
}

const FLAGS = new Set(["--memory-dir", "--archive-dir", "--names", "--manifest", "--min-age-days", "--plan-hash", "--stage-dir", "--backup", "--expect-sha"]);
const SWITCHES = new Set(["--confirm"]);

export function parseArgs(argv) {
  const [mode, ...rest] = argv;
  const opt = { mode };
  for (let i = 0; i < rest.length; i++) {
    const a = rest[i];
    if (SWITCHES.has(a)) opt[a.slice(2)] = true;
    else if (FLAGS.has(a) && i + 1 < rest.length) opt[a.slice(2).replace(/-(\w)/g, (_, c) => c.toUpperCase())] = rest[++i];
    else throw new Error(`unknown or incomplete flag ${a}`);
  }
  return opt;
}

function need(opt, key) {
  if (!opt[key]) throw new Error(`--${key.replace(/[A-Z]/g, (c) => `-${c.toLowerCase()}`)} is required for ${opt.mode}`);
  return opt[key];
}

export function main(argv, out = (l) => process.stdout.write(`${l}\n`)) {
  const opt = parseArgs(argv);
  const minAgeDays = opt.minAgeDays === undefined ? MIN_AGE_DAYS : Number(opt.minAgeDays);
  if (!Number.isInteger(minAgeDays) || minAgeDays < 0) throw new Error("--min-age-days must be a whole number of days");
  if (opt.mode === "plan" || opt.mode === "archive") {
    const memoryDir = need(opt, "memoryDir");
    const names = need(opt, "names").split(",").map((n) => n.trim()).filter(Boolean);
    const p = plan({ memoryDir, names, minAgeDays });
    formatPlan(p).forEach(out);
    if (opt.mode === "plan") return 0;
    if (!opt.confirm) {
      out("DRY RUN: nothing was copied or moved. Add --confirm and --plan-hash to archive.");
      return 0;
    }
    const r = archive({ memoryDir, archiveDir: need(opt, "archiveDir"), names, minAgeDays, expectHash: need(opt, "planHash") });
    out(`ARCHIVED ${r.archived.length} files to ${r.dest}`);
    out(`MANIFEST ${r.manifestPath}`);
    out(`RESTORE: node scripts/memory-archive.mjs restore --manifest ${r.manifestPath} --memory-dir ${memoryDir} --confirm (drop --confirm for a dry run)`);
    return 0;
  }
  if (opt.mode === "restore") {
    const r = restore({ manifestPath: need(opt, "manifest"), memoryDir: need(opt, "memoryDir"), dryRun: !opt.confirm });
    for (const row of r.rows) out(`  ${row.ok ? "ok  " : "BLOCK"}  ${row.name}  ${row.ok ? `${row.already ? "already there" : "would restore"}, sha ${row.sha256.slice(0, 8)} matches` : row.reason}`);
    for (const row of r.rows.filter((x) => x.late)) out(`  WARN   ${row.name}  ${row.name}${HELD} differs from the archived copy: a write came after the move, and its content is kept in that file`);
    const blocked = r.rows.filter((x) => !x.ok).length;
    if (!opt.confirm) {
      out(`DRY RUN: ${r.rows.length - blocked} would restore, ${blocked} blocked. Add --confirm to restore.`);
      return blocked > 0 ? 1 : 0;
    }
    out(`RESTORED ${r.restored.length} files`);
    return 0;
  }
  if (opt.mode === "stage") {
    const r = stage({ memoryDir: need(opt, "memoryDir"), stageDir: need(opt, "stageDir"), names: need(opt, "names").split(",").map((n) => n.trim()).filter(Boolean), minAgeDays });
    out(`STAGED ${r.copied} files: the memory folder as it would be after the archive of ${r.leaving} files`);
    return 0;
  }
  if (opt.mode === "check-state") {
    const r = checkState({ manifestPath: need(opt, "manifest"), memoryDir: need(opt, "memoryDir") });
    out(r.ok ? `STATE OK: the memory folder is what it must be after the archive (${r.now})` : `STATE CHANGED: a memory was added, edited or removed after the archive (now ${r.now}, expected ${r.expected})`);
    return r.ok ? 0 : 1;
  }
  if (opt.mode === "rollback-index") {
    const r = rollbackIndex({ memoryDir: need(opt, "memoryDir"), backup: need(opt, "backup"), expectSha: need(opt, "expectSha"), dryRun: !opt.confirm });
    if (!r.ok) {
      out(`REFUSED: ${r.reason}`);
      return 1;
    }
    out(r.applied ? "INDEX ROLLED BACK: the backup is the index again" : "DRY RUN: the index is still the one that the rebuild wrote, so the rollback would run. Add --confirm.");
    return 0;
  }
  throw new Error("usage: memory-archive.mjs plan|archive|restore|stage|check-state|rollback-index ...");
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try {
    process.exitCode = main(process.argv.slice(2));
  } catch (e) {
    process.stderr.write(`memory-archive: ${e.message}\n`);
    process.exitCode = 2;
  }
}
