#!/usr/bin/env node
/**
 * UKAR Asset Sync — materialize host adapter command/skill files from .ukar/.
 *
 * Usage:
 *   node scripts/sync-ukar-assets.js [--client=opencode] [--dry-run] [--force]
 *   node scripts/sync-ukar-assets.js --mode=copy
 *
 * Defaults:
 *   --client=opencode  only OpenCode is automated for now
 *   --mode=link        create relative symlinks into .ukar/
 *
 * Safety:
 *   - Replaces stale UKAR-managed links.
 *   - Removes obsolete UKAR-managed links whose source no longer exists.
 *   - Does not overwrite regular files unless --force is passed.
 */

import {
  copyFileSync,
  existsSync,
  lstatSync,
  mkdirSync,
  readdirSync,
  readlinkSync,
  rmSync,
  symlinkSync,
} from "node:fs";
import { dirname, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const __dir = dirname(fileURLToPath(import.meta.url));
const PROJECT_ROOT = resolve(__dir, "..");

const args = process.argv.slice(2);
const DRY_RUN = args.includes("--dry-run");
const FORCE = args.includes("--force");

function argValue(name, fallback) {
  const prefix = `${name}=`;
  const found = args.find((arg) => arg.startsWith(prefix));
  return found ? found.slice(prefix.length) : fallback;
}

const CLIENT = argValue("--client", "opencode");
const MODE = argValue("--mode", "link");

if (CLIENT !== "opencode") {
  process.stderr.write(
    "Only --client=opencode is automated. Claude commands need per-command review because many contain host-specific tool names/hooks.\n",
  );
  process.exit(1);
}

if (MODE !== "link" && MODE !== "copy") {
  process.stderr.write("--mode must be link or copy\n");
  process.exit(1);
}

const MAPPINGS = [
  { kind: "commands", source: ".ukar/commands", target: ".opencode/commands" },
  { kind: "skills", source: ".ukar/skills", target: ".opencode/skills" },
];

function mdFiles(dir) {
  const abs = resolve(PROJECT_ROOT, dir);
  if (!existsSync(abs)) return [];
  return readdirSync(abs)
    .filter((name) => name.endsWith(".md"))
    .sort();
}

function isUkarManagedLink(path) {
  try {
    if (!lstatSync(path).isSymbolicLink()) return false;
    return readlinkSync(path).includes(".ukar/");
  } catch {
    return false;
  }
}

function sameLink(path, target) {
  try {
    return lstatSync(path).isSymbolicLink() && readlinkSync(path) === target;
  } catch {
    return false;
  }
}

function remove(path, changes, reason) {
  changes.push(`${reason} ${relative(PROJECT_ROOT, path)}`);
  if (!DRY_RUN) rmSync(path, { force: true });
}

function materialize(source, target, changes) {
  const relTarget = relative(dirname(target), source);

  if (existsSync(target)) {
    const stat = lstatSync(target);
    if (MODE === "link" && sameLink(target, relTarget)) return;

    if (stat.isSymbolicLink() && isUkarManagedLink(target)) {
      remove(target, changes, "~");
    } else if (!FORCE) {
      changes.push(`! keep manual ${relative(PROJECT_ROOT, target)} (use --force to replace)`);
      return;
    } else {
      remove(target, changes, "~");
    }
  }

  changes.push(`+ ${relative(PROJECT_ROOT, target)}`);
  if (DRY_RUN) return;

  mkdirSync(dirname(target), { recursive: true });
  if (MODE === "copy") {
    copyFileSync(source, target);
  } else {
    symlinkSync(relTarget, target);
  }
}

function removeObsoleteLinks(mapping, desiredNames, changes) {
  const targetDir = resolve(PROJECT_ROOT, mapping.target);
  if (!existsSync(targetDir)) return;

  for (const name of mdFiles(mapping.target)) {
    if (desiredNames.has(name)) continue;
    const target = resolve(targetDir, name);
    if (isUkarManagedLink(target)) remove(target, changes, "-");
  }
}

const changes = [];

for (const mapping of MAPPINGS) {
  const sourceDir = resolve(PROJECT_ROOT, mapping.source);
  const targetDir = resolve(PROJECT_ROOT, mapping.target);
  const names = mdFiles(mapping.source);
  const desiredNames = new Set(names);

  mkdirSync(targetDir, { recursive: true });
  removeObsoleteLinks(mapping, desiredNames, changes);

  for (const name of names) {
    materialize(resolve(sourceDir, name), resolve(targetDir, name), changes);
  }
}

if (changes.length === 0) {
  console.log("UKAR assets already synced for OpenCode.");
} else {
  console.log(changes.join("\n"));
  if (DRY_RUN) console.log("\n[dry-run] No files written.");
}
