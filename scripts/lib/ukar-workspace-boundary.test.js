import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, realpathSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, describe, it } from "node:test";
import { checkWorkspaceBoundary, findGitRoot, resolveAllowedRoots } from "./ukar-workspace-boundary.js";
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

  it("finds enclosing git roots and returns null outside repos", () => {
    assert.equal(findGitRoot(join(repoA, "sub", "file.go")), repoA);
    assert.equal(findGitRoot(join(scratchDir, "notes.md")), null);
  });

  it("resolves orchestrator and sibling component repos in the same group", () => {
    const fakeFetch = (url) => {
      if (url.endsWith("/tools/workspace.resolve-path")) {
        return { workspace: { ID: "comp-a", ParentWorkspaceID: "orch", Directory: repoA, GitRoot: repoA } };
      }
      if (url.endsWith("/tools/workspace.list")) {
        return [
          { ID: "comp-a", ParentWorkspaceID: "orch", Directory: repoA, GitRoot: repoA },
          { ID: "comp-b", ParentWorkspaceID: "orch", Directory: repoB, GitRoot: repoB },
          { ID: "unrelated", ParentWorkspaceID: "", Directory: repoC, GitRoot: repoC },
        ];
      }
      return {};
    };
    const allowed = resolveAllowedRoots(repoA, { fetchJson: fakeFetch });
    assert.ok(allowed.includes(repoA));
    assert.ok(allowed.includes(repoB));
    assert.ok(!allowed.includes(repoC));
  });

  it("fails safe to only the session repo when ukar-core is unreachable", () => {
    const allowed = resolveAllowedRoots(repoA, {
      fetchJson: () => { throw new Error("connection refused"); },
    });
    assert.deepEqual(allowed, [repoA]);
  });

  it("blocks Write/Edit in unrelated repos and allows session, group, and scratch paths", () => {
    const allowedRoots = [repoA, repoB];
    assert.equal(checkWorkspaceBoundary({ toolName: "Write", args: { file_path: join(repoA, "a.txt") }, cwd: repoA, allowedRoots }), null);
    assert.equal(checkWorkspaceBoundary({ toolName: "Edit", args: { file_path: join(repoB, "b.txt") }, cwd: repoA, allowedRoots }), null);
    assert.equal(checkWorkspaceBoundary({ toolName: "Write", args: { file_path: join(scratchDir, "tmp.txt") }, cwd: repoA, allowedRoots }), null);

    const blocked = checkWorkspaceBoundary({ toolName: "Write", args: { file_path: join(repoC, "evil.txt") }, cwd: repoA, allowedRoots });
    assert.ok(blocked && blocked.includes("Cross-workspace mutation blocked"));
  });

  it("blocks mutating git/cd shell commands in unrelated repos and allows read-only inspection", () => {
    const allowedRoots = [repoA, repoB];
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `git -C ${repoC} commit -m "x"` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && git push` }, cwd: repoA, allowedRoots }));
    assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && echo x > file.txt` }, cwd: repoA, allowedRoots }));
    assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `cd ${repoC} && git status` }, cwd: repoA, allowedRoots }), null);
    assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: `git -C ${repoB} commit -m "ok"` }, cwd: repoA, allowedRoots }), null);
  });

  it("blocks mutating gh --repo outside group and honors UKAR_ALLOWED_CROSS_REPOS", () => {
    const allowedRoots = [repoA];
    const prev = process.env.UKAR_ALLOWED_CROSS_REPOS;
    try {
      delete process.env.UKAR_ALLOWED_CROSS_REPOS;
      assert.ok(checkWorkspaceBoundary({ toolName: "Bash", args: { command: "gh pr merge 1 --repo other/unrelated" }, cwd: repoA, allowedRoots }));
      assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: "gh pr merge 1 --repo owner/repo-a" }, cwd: repoA, allowedRoots }), null);
      assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: "gh pr view 1 --repo other/unrelated" }, cwd: repoA, allowedRoots }), null);

      process.env.UKAR_ALLOWED_CROSS_REPOS = "samuraisatoshi/homebrew-tap";
      assert.equal(checkWorkspaceBoundary({ toolName: "Bash", args: { command: "gh pr create --repo samuraisatoshi/homebrew-tap --title x" }, cwd: repoA, allowedRoots }), null);
    } finally {
      if (prev === undefined) delete process.env.UKAR_ALLOWED_CROSS_REPOS;
      else process.env.UKAR_ALLOWED_CROSS_REPOS = prev;
    }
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
