/**
 * Go test step of the kanban review gate (CD-KANBAN-REVIEW-GATE-GO-CACHE).
 *
 * The gate accepts a passing result from the Go test cache, so a slow package passes after the agent ran its tests.
 * Go keys the cache on the source, the dependencies, the files and the env vars a test reads. It never caches a failure.
 * Scope doc: obsidian-vault/12-Scope-Docs/CD-KANBAN-REVIEW-GATE-GO-CACHE.md.
 */

import { spawn } from "node:child_process";
import { existsSync } from "node:fs";
import { join } from "node:path";

const NON_GO_EXTENSIONS = [".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".py", ".sh"];

/**
 * isNonGoUnit tells if a unit path names a non-Go source file: no folder has that path, and the path plus a
 * non-Go extension is a file. A mistyped Go unit matches no file, so the gate still refuses it.
 */
export function isNonGoUnit(pkgPath, repoRoot) {
  const abs = join(repoRoot || process.cwd(), pkgPath);
  if (existsSync(abs)) return false;
  return NON_GO_EXTENSIONS.some(ext => existsSync(abs + ext));
}

// The go test -timeout is part of the cache key: the agent command and the gate command must use the same value.
export const GO_TEST_TIMEOUT = "10m";
// The hook must stay fast: a run with no cached pass stops after this wait.
export const GATE_WAIT_MS = 35_000;

/** goTestArgs gives the go arguments of the gate. No shell runs them, so the unit name cannot inject a command. */
export function goTestArgs(pkgPath) {
  return ["test", "-timeout", GO_TEST_TIMEOUT, `./${pkgPath}/...`];
}

/** goTestCommand gives the same command as text: the agent runs it first to fill the cache. */
export function goTestCommand(pkgPath) {
  return ["go", ...goTestArgs(pkgPath)].join(" ");
}

/**
 * runGroup runs file with args as the leader of a new process group. On timeout it kills the whole group, so no
 * test binary of go test stays alive after the gate gives its answer. It resolves { code, timedOut, output, pid }.
 */
export function runGroup(file, args, { cwd, timeoutMs }) {
  return new Promise(resolve => {
    const child = spawn(file, args, { cwd, detached: true, stdio: ["ignore", "pipe", "pipe"] });
    let output = "";
    let timedOut = false;
    const keep = chunk => { if (output.length < 4000) output += chunk.toString(); };
    child.stdout.on("data", keep);
    child.stderr.on("data", keep);
    const timer = setTimeout(() => {
      timedOut = true;
      try { process.kill(-child.pid, "SIGKILL"); } catch { /* the group already exited */ }
    }, timeoutMs);
    child.on("error", err => { clearTimeout(timer); resolve({ code: -1, timedOut, output: String(err), pid: child.pid }); });
    child.on("close", code => { clearTimeout(timer); resolve({ code, timedOut, output, pid: child.pid }); });
  });
}

/** runGoTest runs the package tests. It resolves { passed: true } only when go test exits 0. */
export async function runGoTest(pkgPath, repoRoot, { run = runGroup, waitMs = GATE_WAIT_MS } = {}) {
  const cmd = goTestCommand(pkgPath);
  const cwd = repoRoot || process.cwd();
  const r = await run("go", goTestArgs(pkgPath), { cwd, timeoutMs: waitMs });
  if (r.timedOut) {
    return {
      passed: false,
      output: `no cached pass, and the run took over ${waitMs / 1000}s. In ${cwd} run: ${cmd} ; then move the task again.`,
    };
  }
  if (r.code === 0) return { passed: true };
  return { passed: false, output: r.output.substring(0, 400) };
}
