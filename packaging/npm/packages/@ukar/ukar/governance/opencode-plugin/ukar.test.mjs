/**
 * Tests for governance/opencode-plugin/ukar.ts, the copy of the UKAR OpenCode
 * governance plugin bundled into the @ukar/ukar npm package and copied verbatim
 * by postinstall.js (registerOpencodePlugin) to every npm-installed user's
 * ~/.config/opencode/plugins/ukar.ts (CD-OPENCODE-PLUGIN-PACKAGING-SYNC).
 *
 * This file must stay byte-identical to .opencode/plugins/ukar.ts in the
 * monorepo root -- it is the same plugin, just packaged for distribution.
 * See .opencode/plugins/ukar.test.mjs for the canonical test suite; this file
 * mirrors it, adapted for this copy's different on-disk depth (this one lives
 * 7 directories below the monorepo root instead of 2, so its own unset-env
 * UKAR_CORE_REPO fallback resolves to the npm package root -- which does NOT
 * ship scripts/lib/* -- not to the monorepo root).
 *
 * Run with: node --experimental-strip-types --test \
 *   "packaging/npm/packages/@ukar/ukar/governance/opencode-plugin/ukar.test.mjs"
 */

import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { pathToFileURL, fileURLToPath } from "node:url";
import path from "node:path";

const PLUGIN_PATH = new URL("./ukar.ts", import.meta.url).pathname;


// Walk up from this file to find the monorepo root (marked by
// scripts/lib/ukar-policy.js existing alongside it) rather than hardcoding a
// fixed number of ".." segments, which would silently rot if this package
// ever moves within the repo.
function findMonorepoRoot() {
  let dir = path.dirname(fileURLToPath(import.meta.url));
  for (let i = 0; i < 15; i++) {
    if (existsSync(path.join(dir, "scripts", "lib", "ukar-policy.js"))) return dir;
    const parent = path.dirname(dir);
    if (parent === dir) break;
    dir = parent;
  }
  throw new Error("could not locate monorepo root (scripts/lib/ukar-policy.js) above " + PLUGIN_PATH);
}
const MONOREPO_ROOT = findMonorepoRoot();

/** Minimal fake v2 Context: captures tool/session hook callbacks by name. */
function makeFakeCtx() {
  const toolHooks = {};
  const sessionHooks = {};
  const ctx = {
    tool: {
      hook: async (name, cb) => {
        toolHooks[name] = cb;
        return { dispose: async () => {} };
      },
    },
    session: {
      hook: async (name, cb) => {
        sessionHooks[name] = cb;
        return { dispose: async () => {} };
      },
    },
  };
  return { ctx, toolHooks, sessionHooks };
}

async function loadPluginWith(ukarCoreRepo) {
  const prev = process.env.UKAR_CORE_REPO;
  if (ukarCoreRepo === undefined) delete process.env.UKAR_CORE_REPO;
  else process.env.UKAR_CORE_REPO = ukarCoreRepo;
  try {
    const mod = await import(`${pathToFileURL(PLUGIN_PATH).href}?t=${Date.now()}-${Math.random()}`);
    const { ctx, toolHooks } = makeFakeCtx();
    assert.equal(mod.default.id, "ukar");
    await mod.default.setup(ctx);
    assert.equal(typeof toolHooks["execute.before"], "function", "execute.before hook must be registered by setup()");
    return toolHooks["execute.before"];
  } finally {
    if (prev === undefined) delete process.env.UKAR_CORE_REPO;
    else process.env.UKAR_CORE_REPO = prev;
  }
}

async function probe(executeBefore) {
  try {
    await executeBefore({ tool: "bash", input: { command: "git push --force origin feature/test" } });
    return { blocked: false };
  } catch (err) {
    return { blocked: true, message: err.message };
  }
}

test("UKAR_CORE_REPO unset: this copy's default relative resolution lands in the npm package root, which ships no scripts/lib -- fails open (unlike .opencode/plugins/ukar.ts, which lives 2 levels under the monorepo root)", async () => {
  const executeBefore = await loadPluginWith(undefined);
  const result = await probe(executeBefore);
  assert.equal(result.blocked, false, "package root has no scripts/lib -- governance must no-op, not throw");
});

test("UKAR_CORE_REPO pointing at the real ukar-core checkout: governance fires (global-install scenario)", async () => {
  const executeBefore = await loadPluginWith(MONOREPO_ROOT);
  const result = await probe(executeBefore);
  assert.equal(result.blocked, true);
  assert.match(result.message, /GOVERNANCE VIOLATION/);
});

test("UKAR_CORE_REPO pointing at a nonexistent path: fails open, never throws, plugin stays loaded", async () => {
  const executeBefore = await loadPluginWith("/tmp/this-path-does-not-exist-ukar-core-xyz-test");
  const result = await probe(executeBefore);
  assert.equal(result.blocked, false, "must allow (no-op governance) instead of throwing");
});

async function withFetchStub(handler, fn) {
  const original = globalThis.fetch;
  globalThis.fetch = handler;
  try {
    return await fn();
  } finally {
    globalThis.fetch = original;
  }
}

function fakeUkarCoreFetch(req, init) {
  const url = typeof req === "string" ? req : req.url;
  const body = init?.body ? JSON.parse(init.body) : {};
  if (url.includes("/tools/workspace.info")) {
    const ok = typeof body.directory === "string" && body.directory.startsWith("/fake-project");
    return Promise.resolve({
      ok,
      json: () => Promise.resolve(ok ? { ID: "test-ws" } : {}),
    });
  }
  if (url.includes("/tools/kanban.card-list")) {
    const ok = body.workspace_id === "test-ws";
    return Promise.resolve({
      ok: true,
      json: () => Promise.resolve({ cards: ok ? [{ id: "CD-FAKE-1" }] : [] }),
    });
  }
  return Promise.resolve({ ok: false, json: () => Promise.resolve({}) });
}

test("tool.execute.before resolves workspace from file_path, not just UKAR_WORKSPACE_ID, when editing the real project", async () => {
  delete process.env.UKAR_WORKSPACE_ID;
  const executeBefore = await loadPluginWith(MONOREPO_ROOT);
  await withFetchStub(fakeUkarCoreFetch, async () => {
    await executeBefore({ tool: "write", input: { filePath: "/fake-project/src/sub/dir/file.go" } });
  });
});

test("tool.execute.before still blocks when file_path resolves to no workspace with a doing card", async () => {
  delete process.env.UKAR_WORKSPACE_ID;
  const executeBefore = await loadPluginWith(MONOREPO_ROOT);
  await withFetchStub(fakeUkarCoreFetch, async () => {
    await assert.rejects(
      () => executeBefore({ tool: "write", input: { filePath: "/completely-unrelated/external/file.go" } }),
      /No card in 'doing' status/,
    );
  });
});

// Regression guard (CD-OPENCODE-PLUGIN-DEDUP-BUILDSTEP): this copy must stay
// byte-identical to the monorepo source. npm run build (sync-opencode-plugin.js)
// keeps it that way automatically -- this test makes a silent divergence (one
// copy edited, build not re-run) fail loud instead of shipping a stale plugin.
test("stays byte-identical to the monorepo source (.opencode/plugins/ukar.ts)", () => {
  const source = path.join(MONOREPO_ROOT, ".opencode", "plugins", "ukar.ts");
  const sourceText = readFileSync(source, "utf8");
  const copyText = readFileSync(fileURLToPath(new URL("./ukar.ts", import.meta.url)), "utf8");
  assert.equal(
    copyText,
    sourceText,
    "governance/opencode-plugin/ukar.ts has drifted from .opencode/plugins/ukar.ts -- run `npm run build` in packaging/npm/packages/@ukar/ukar to resync",
  );
});
