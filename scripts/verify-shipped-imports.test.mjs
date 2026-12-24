/**
 * Tests for scripts/verify-shipped-imports.mjs (CD-RELEASE-0-5-6).
 * Run with: node --test scripts/verify-shipped-imports.test.mjs
 */
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { findMissingImports } from "./verify-shipped-imports.mjs";

const SCRIPT = new URL("./verify-shipped-imports.mjs", import.meta.url).pathname;

function stagedPackage(files) {
  const dir = mkdtempSync(join(tmpdir(), "ukar-shipped-"));
  for (const [path, text] of Object.entries(files)) {
    mkdirSync(join(dir, path, ".."), { recursive: true });
    writeFileSync(join(dir, path), text);
  }
  return dir;
}

test("a package whose scripts import only shipped files is accepted", () => {
  const dir = stagedPackage({
    "scripts/lib/ukar-policy.js": 'import { x } from "./ukar-tool-ref.js";\n',
    "scripts/lib/ukar-tool-ref.js": "export const x = 1;\n",
    "scripts/hooks/guardrails.js": 'import { x } from "../lib/ukar-tool-ref.js";\n',
    ".opencode/plugins/ukar.ts": 'await import(resolve(root, "scripts", "lib", "ukar-tool-ref.js"));\n',
  });
  assert.deepEqual(findMissingImports(dir), []);
  const run = spawnSync("node", [SCRIPT, dir], { encoding: "utf8" });
  assert.equal(run.status, 0, run.stderr);
});

test("a missing file is reported for a static import, a hook import and the plugin's path join", () => {
  const dir = stagedPackage({
    "scripts/lib/ukar-policy.js": 'import { x } from "./ukar-tool-ref.js";\n',
    "scripts/hooks/guardrails.js": 'import { x } from "../lib/ukar-tool-ref.js";\n',
    ".opencode/plugins/ukar.ts": 'await import(resolve(root, "scripts", "lib", "ukar-tool-ref.js"));\n',
  });
  assert.deepEqual(findMissingImports(dir).sort(), [
    ".opencode/plugins/ukar.ts -> scripts/lib/ukar-tool-ref.js",
    "scripts/hooks/guardrails.js -> ../lib/ukar-tool-ref.js",
    "scripts/lib/ukar-policy.js -> ./ukar-tool-ref.js",
  ]);
  const run = spawnSync("node", [SCRIPT, dir], { encoding: "utf8" });
  assert.equal(run.status, 1);
  assert.match(run.stderr, /3 shipped import\(s\)/);
});

test("node: imports, package imports and test files are not judged", () => {
  const dir = stagedPackage({
    "scripts/lib/a.js": 'import fs from "node:fs";\nimport { z } from "zod";\n',
    "scripts/lib/a.test.js": 'import { y } from "./not-shipped-on-purpose.js";\n',
  });
  assert.deepEqual(findMissingImports(dir), []);
});

test("a missing directory argument is a usage error, not a pass", () => {
  const run = spawnSync("node", [SCRIPT, "/nonexistent/ukar-package"], { encoding: "utf8" });
  assert.equal(run.status, 2);
});
