import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, realpathSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, describe, it } from "node:test";
import { checkWorkspaceBoundary, clearAllowedRootsCache, findGitRoot, normalizeUkarBase, resolveAllowedRoots } from "./ukar-workspace-boundary.js";
import { evaluatePolicy } from "./ukar-policy.js";

const tmpRoots = [];

function makeRepo(name, originUrl = "") {
  const dir = realpathSync(mkdtempSync(join(tmpdir(), `ukar-bnd-${name}-`)));
  tmpRoots.push(dir);
  execFileSync("git", ["init", "-q", dir]);
  if (originUrl) {
    execFileSync("git", ["-C", dir, "remote", "add", "origin", originUrl]);
  }
  return dir;
}

after(() => {
  for (const dir of tmpRoots) {
    rmSync(dir, { recursive: true, force: true });
  }
});

describe("ukar-workspace-boundary (CD-WSBND-01)", () => {
  const repoA = makeRepo("a", "https://github.com/owner/repo-a.git");
  const repoB = makeRepo("b", "https://github.com/owner/repo-b.git");
  const repoC = makeRepo("c", "https://github.com/other/repo-c.git");
  const scratchDir = realpathSync(mkdtempSync(join(tmpdir(), "ukar-bnd-scratch-")));
  tmpRoots.push(scratchDir);

  it("normalizes IPv4, IPv6, port-only, and URL UKAR_ADDR values", () => {
    assert.equal(normalizeUkarBase(""), "http://127.0.0.1:6583");
    assert.equal(normalizeUkarBase("127.0.0.1:7000"), "http://127.0.0.1:7000");
    assert.equal(normalizeUkarBase("[::1]:6583"), "http://[::1]:6583");
    assert.equal(normalizeUkarBase(":6590"), "http://127.0.0.1:6590");
    assert.equal(normalizeUkarBase("6591"), "http://127.0.0.1:6591");
    assert.equal(normalizeUkarBase("https://ukar.example:8443/"), "https://ukar.example:8443");
  });

  it("finds enclosing git roots and returns null outside repos", () => {
    assert.equal(findGitRoot(join(repoA, "sub", "file.go")), repoA);
    assert.equal(findGitRoot(join(scratchDir, "notes.md")), null);
  });

  it("resolves group roots using live GET workspace.list + POST workspace.info contract", () => {
    const calls = [];
    const details = {
      "comp-a": { ID: "comp-a", ParentWorkspaceID: "orch", Directory: repoA, GitRoot: repoA },
      "comp-b": { ID: "comp-b", ParentWorkspaceID: "orch", Directory: repoB, GitRoot: repoB },
      unrelated: { ID: "unrelated", ParentWorkspaceID: "", Directory: repoC, GitRoot: repoC },
    };
    const fakeFetch = (url, body, method) => {
      calls.push({ url, body, method });
      if (url.endsWith("/tools/workspace.resolve-path")) {
        assert.equal(method, "POST");
        return { workspace: details["comp-a"] };
      }
      if (url.endsWith("/tools/workspace.list")) {
        assert.equal(method, "GET");
        return {
          total: 3,
          workspaces: [
            { id: "comp-a", name: "Comp A", directory: repoA, status: "active" },
            { id: "comp-b", name: "Comp B", directory: repoB, status: "active" },
            { id: "unrelated", name: "Unrelated", directory: repoC, status: "active" },
          ],
        };
      }
      if (url.endsWith("/tools/workspace.info")) {
        assert.equal(method, "POST");
        return details[body.id];
      }
      return {};
    };
    const allowed = resolveAllowedRoots(repoA, { fetchJson: fakeFetch });
    assert.ok(allowed.includes(repoA));
    assert.ok(allowed.includes(repoB));
    assert.ok(!allowed.includes(repoC));
    assert.equal(calls.filter((c) => c.url.endsWith("/tools/workspace.info")).length, 3);
  });

  it("fails safe to only the session repo when ukar-core is unreachable", () => {
    const allowed = resolveAllowedRoots(repoA, {
      fetchJson: () => { throw new Error("connection refused"); },
    });
    assert.deepEqual(allowed, [repoA]);
  });

  it("blocks Write/Edit/MultiEdit/NotebookEdit in unrelated repos and allows group/scratch", () => {
    const allowedRoots = [repoA, repoB];
    assert.equal(checkWorkspaceBoundary({ toolName: "Write", args: { file_path: join(repoA, "a.txt") }, cwd: repoA, allowedRoots }), null);
    assert.equal(checkWorkspaceBoundary({ toolName: "Edit", args: { file_path: join(repoB, "b.txt") }, cwd: repoA, allowedRoots }), null);
    assert.equal(checkWorkspaceBoundary({ toolName: "Write", args: { file_path: join(scratchDir, "tmp.txt") }, cwd: repoA, allowedRoots }), null);

    for (const toolName of ["Write", "Edit", "MultiEdit"]) {
      const blocked = checkWorkspaceBoundary({ toolName, args: { file_path: join(repoC, "evil.txt") }, cwd: repoA, allowedRoots });
      assert.ok(blocked && blocked.includes("Cross-workspace mutation blocked"), toolName);
    }
    const nbBlocked = checkWorkspaceBoundary({
      toolName: "NotebookEdit",
      args: { notebook_path: join(repoC, "nb.ipynb") },
      cwd: repoA,
      allowedRoots,
    });
    assert.ok(nbBlocked && nbBlocked.includes("Cross-workspace mutation blocked"));
  });

  it("blocks mutating git/cd shell commands across flags and newlines without false positives", () => {
    const allowedRoots = [repoA, repoB];
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `git -C ${repoC} commit -m "x"` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `git -C ${repoC} -c user.name=x commit -m "x"` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `git -C ${repoC} --no-pager commit -m "x"` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `git -c k=v -C ${repoC} push` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && git push` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && echo x > file.txt` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC}\nrm -rf x` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && sed -i 's/a/b/' f.txt` }, cwd: repoA, allowedRoots }));

    // Read-only inspections and segment isolation must stay allowed.
    assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && git status` }, cwd: repoA, allowedRoots }), null);
    assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && go test ./...` }, cwd: repoA, allowedRoots }), null);
    assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && git status && cd ${repoA} && npm test` }, cwd: repoA, allowedRoots }), null);
    assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && git status && cd ${repoA} && rm -f tmp` }, cwd: repoA, allowedRoots }), null);
    assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `git -C ${repoB} commit -m "ok"` }, cwd: repoA, allowedRoots }), null);
    assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `(cd ${repoC} && git status) && rm -f tmp` }, cwd: repoA, allowedRoots }), null);
  });

  it("blocks mutating gh --repo/-R in any flag position and honors UKAR_ALLOWED_CROSS_REPOS", () => {
    const allowedRoots = [repoA];
    const prev = process.env.UKAR_ALLOWED_CROSS_REPOS;
    try {
      delete process.env.UKAR_ALLOWED_CROSS_REPOS;
      assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: "gh pr merge 1 --repo other/unrelated" }, cwd: repoA, allowedRoots }));
      assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: "gh -R other/unrelated pr merge 1" }, cwd: repoA, allowedRoots }));
      assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: "gh --repo=other/unrelated pr create --title x" }, cwd: repoA, allowedRoots }));
      assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: "gh -Rother/unrelated pr close 2" }, cwd: repoA, allowedRoots }));
      assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: "gh -R other/unrelated issue create --title x" }, cwd: repoA, allowedRoots }));
      assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: "gh workflow run ci.yml -R other/unrelated" }, cwd: repoA, allowedRoots }));

      assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: "gh pr merge 1 --repo owner/repo-a" }, cwd: repoA, allowedRoots }), null);
      assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: "gh pr view 1 --repo other/unrelated" }, cwd: repoA, allowedRoots }), null);

      process.env.UKAR_ALLOWED_CROSS_REPOS = "samuraisatoshi/homebrew-tap";
      assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: "gh pr create --repo samuraisatoshi/homebrew-tap --title x" }, cwd: repoA, allowedRoots }), null);
    } finally {
      if (prev === undefined) delete process.env.UKAR_ALLOWED_CROSS_REPOS;
      else process.env.UKAR_ALLOWED_CROSS_REPOS = prev;
    }
  });

  it("blocks v1.13.0 LOW edge cases (&>, node -e --test, env -u/-C, --git-dir=)", () => {
    const allowedRoots = [repoA];
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && echo hi &> out.txt` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && node -e "require('fs').writeFileSync('x','y')" --test` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && node -e"x" --test` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && node --eval="x" --test` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && env -u FOO rm -rf x` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `env -C ${repoC} rm -rf x` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `env --chdir=${repoC} touch evil` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `git --git-dir=${join(repoC, ".git")} commit -m x` }, cwd: repoA, allowedRoots }));
    // Read-only `node --test` remains allowed.
    assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && node --test` }, cwd: repoA, allowedRoots }), null);
  });

  it("caches resolved allowed roots with short TTL and invalidates on error", () => {
    clearAllowedRootsCache();
    let calls = 0;
    let shouldFail = false;
    const fakeFetch = (url, body) => {
      calls++;
      if (shouldFail) throw new Error("boom");
      if (url.endsWith("/tools/workspace.resolve-path")) return { workspace: { ID: "a", Directory: repoA } };
      if (url.endsWith("/tools/workspace.list")) return { workspaces: [{ id: "a" }] };
      if (url.endsWith("/tools/workspace.info")) return { ID: body.id, Directory: repoA, GitRoot: repoA };
      return {};
    };
    resolveAllowedRoots(repoA, { fetchJson: fakeFetch, useCache: true, cacheTtlMs: 5000 });
    assert.equal(calls, 3);
    resolveAllowedRoots(repoA, { fetchJson: fakeFetch, useCache: true, cacheTtlMs: 5000 });
    assert.equal(calls, 3, "second call within TTL must hit cache");

    clearAllowedRootsCache();
    shouldFail = true;
    assert.deepEqual(resolveAllowedRoots(repoA, { fetchJson: fakeFetch, useCache: true, cacheTtlMs: 5000 }), [repoA]);
  });

  it("wires workspace.block-cross-repo-mutation into evaluatePolicy", () => {
    writeFileSync(join(repoC, "victim.txt"), "safe");
    const violations = evaluatePolicy({
      client: "claude-code",
      toolName: "Write",
      args: { file_path: join(repoC, "victim.txt") },
      cwd: repoA,
    });
    assert.ok(violations.some((v) => v.id === "workspace.block-cross-repo-mutation"), JSON.stringify(violations));
  });
});
