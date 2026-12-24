#!/usr/bin/env node
/**
 * Fails when a script shipped in a release package imports a file the package
 * does not contain (CD-RELEASE-0-5-6: scripts/lib/ukar-policy.js imported
 * ukar-tool-ref.js, which the explicit file list of scripts/package.sh left out,
 * so the installed policy engine could not load).
 *
 * Usage: node scripts/verify-shipped-imports.mjs <staged package directory>
 *
 * Scans scripts/hooks, scripts/lib and .opencode/plugins of the staged package for
 * relative imports (static and dynamic with a literal path) and for the
 * resolve(root, "scripts", "lib", "<file>") form the OpenCode plugin uses.
 */
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";
import { pathToFileURL } from "node:url";

const SCANNED_DIRS = ["scripts/hooks", "scripts/lib", ".opencode/plugins"];
const SHIPPED_SOURCE = /\.(m?js|ts)$/;
const TEST_SOURCE = /\.test\.(m?js|ts)$/;
const RELATIVE_IMPORT = /(?:from|import)\s*\(?\s*["'](\.{1,2}\/[^"']+)["']/g;
const LIB_PATH_JOIN = /["']scripts["']\s*,\s*["']lib["']\s*,\s*["']([^"']+)["']/g;

/** Returns the list of "file -> missing target" problems of a staged package. */
export function findMissingImports(packageDir) {
  const root = resolve(packageDir);
  const problems = [];
  for (const dir of SCANNED_DIRS) {
    const absDir = join(root, dir);
    if (!existsSync(absDir)) continue;
    for (const name of readdirSync(absDir)) {
      if (!SHIPPED_SOURCE.test(name) || TEST_SOURCE.test(name)) continue;
      const file = join(absDir, name);
      const text = readFileSync(file, "utf8");
      for (const m of text.matchAll(RELATIVE_IMPORT)) {
        if (!existsSync(resolve(dirname(file), m[1]))) problems.push(`${relative(root, file)} -> ${m[1]}`);
      }
      for (const m of text.matchAll(LIB_PATH_JOIN)) {
        if (!existsSync(join(root, "scripts", "lib", m[1]))) problems.push(`${relative(root, file)} -> scripts/lib/${m[1]}`);
      }
    }
  }
  return problems;
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  const dir = process.argv[2];
  if (!dir || !existsSync(dir)) {
    console.error("usage: node scripts/verify-shipped-imports.mjs <staged package directory>");
    process.exit(2);
  }
  const problems = findMissingImports(dir);
  if (problems.length > 0) {
    console.error(`[verify-shipped-imports] ${problems.length} shipped import(s) point at a file the package does not contain:`);
    for (const p of problems) console.error(`  ${p}`);
    process.exit(1);
  }
  console.log("[verify-shipped-imports] every relative import of the shipped scripts resolves inside the package");
}
