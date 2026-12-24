#!/usr/bin/env node
/**
 * sync-opencode-plugin.js (CD-OPENCODE-PLUGIN-DEDUP-BUILDSTEP)
 *
 * Copies .opencode/plugins/ukar.ts (the monorepo's canonical, hand-edited
 * OpenCode governance plugin) to governance/opencode-plugin/ukar.ts in THIS
 * package, which is what postinstall.js ships to npm-installed users'
 * ~/.config/opencode/plugins/ukar.ts.
 *
 * Why a copy-on-build script and not a symlink: this repo's own installer
 * already treats symlinking this exact kind of file as unsafe outside
 * macOS/Linux (see CD-OPENCODE-PLUGIN-INSTALL-DOCS-SYMLINK) -- a git-tracked
 * symlink checks out as a plain text file containing the link target path on
 * Windows clones without core.symlinks enabled, silently breaking the
 * plugin for that contributor. A build-time copy plus the byte-identity
 * test in ukar.test.mjs gives the same single-source-of-truth guarantee
 * without ever putting a symlink in git history.
 *
 * Run as part of `npm run build` for this package. Exits non-zero (and
 * leaves the destination untouched) if the monorepo root can't be located,
 * so a broken checkout fails loud instead of silently publishing a stale
 * plugin copy.
 */
"use strict";

const fs = require("node:fs");
const path = require("node:path");

const PACKAGE_ROOT = path.join(__dirname, "..");
const DEST = path.join(PACKAGE_ROOT, "governance", "opencode-plugin", "ukar.ts");

function findMonorepoRoot() {
  let dir = PACKAGE_ROOT;
  for (let i = 0; i < 15; i++) {
    if (fs.existsSync(path.join(dir, "scripts", "lib", "ukar-policy.js"))) return dir;
    const parent = path.dirname(dir);
    if (parent === dir) break;
    dir = parent;
  }
  throw new Error(
    "sync-opencode-plugin: could not locate monorepo root (scripts/lib/ukar-policy.js) above " + PACKAGE_ROOT,
  );
}

function main() {
  const root = findMonorepoRoot();
  const source = path.join(root, ".opencode", "plugins", "ukar.ts");
  if (!fs.existsSync(source)) {
    throw new Error("sync-opencode-plugin: source not found: " + source);
  }
  const content = fs.readFileSync(source, "utf8");
  fs.mkdirSync(path.dirname(DEST), { recursive: true });
  fs.writeFileSync(DEST, content, "utf8");
  console.log("sync-opencode-plugin: copied " + source + " -> " + DEST);
}

main();
