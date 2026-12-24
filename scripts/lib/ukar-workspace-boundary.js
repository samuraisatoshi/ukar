/**
 * UKAR cross-workspace boundary enforcement (CD-WSBND-01).
 *
 * Allows file mutations and mutating git/gh commands strictly within the
 * session repository and repositories sharing the same orchestrator/component
 * workspace group. Read-only inspection and non-repo scratch files remain allowed.
 */

import { existsSync, realpathSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { homedir } from "node:os";
import { basename, dirname, resolve as resolvePath, sep as PATH_SEP } from "node:path";

const MUTATION_TOOLS = new Set(["Write", "Edit"]);
const SHELL_TOOLS = new Set(["Bash", "bash", "shell", "Shell"]);
const DEFAULT_UKAR_BASE = `http://127.0.0.1:${process.env.UKAR_ADDR?.split(":")[1] ?? "6583"}`;

const GIT_MUTATING_SUBCMDS = new Set([
  "add", "am", "apply", "branch", "checkout", "cherry-pick", "clean", "commit",
  "merge", "mv", "push", "rebase", "reset", "restore", "revert", "rm", "stash",
  "switch", "tag", "worktree",
]);

const MUTATING_BIN_RE =
  /(?:^|[;&|]\s*)(?:sudo\s+)?(?:sed\b[^\n]*-i|tee\b|rm\b|mv\b|cp\b|chmod\b|chown\b|python3?\b|node\b|perl\b|ruby\b|cargo\b|go\b|npm\b|gh\b\s+(?:pr|repo|release)\s+(?:create|merge|edit|close|reopen|comment|review|delete|rename|archive|upload))/;

const REDIRECT_WRITE_RE = /(?:^|[^0-9&])>{1,2}\s*(?!\/dev\/null\b)/;

const GH_MUTATING_RE =
  /\bgh\s+(?:pr\s+(?:create|merge|edit|close|reopen|comment|review)|repo\s+(?:create|delete|edit|rename|archive)|release\s+(?:create|delete|edit|upload))\b[^;&|\n]*/g;

function expandHome(p) {
  if (p === "~" || p.startsWith("~/")) {
    return homedir() + p.slice(1);
  }
  return p;
}

function unquote(s) {
  if (!s) return "";
  if ((s.startsWith('"') && s.endsWith('"')) || (s.startsWith("'") && s.endsWith("'"))) {
    return s.slice(1, -1);
  }
  return s;
}

function realpathOrResolved(targetPath) {
  const abs = resolvePath(expandHome(targetPath));
  try {
    return realpathSync(abs);
  } catch {
    const parent = dirname(abs);
    if (parent === abs) return abs;
    return realpathOrResolved(parent) + PATH_SEP + basename(abs);
  }
}

/**
 * Walks ancestors from targetPath to locate the enclosing Git repository root,
 * or returns null when targetPath is outside any Git repository.
 */
export function findGitRoot(targetPath) {
  if (!targetPath || typeof targetPath !== "string") return null;
  let cur = realpathOrResolved(targetPath);
  for (;;) {
    if (existsSync(cur + PATH_SEP + ".git")) {
      return cur;
    }
    const parent = dirname(cur);
    if (parent === cur) return null;
    cur = parent;
  }
}

function parseGithubSlugFromRemote(url) {
  if (!url || typeof url !== "string") return null;
  const trimmed = url.trim();
  const match = trimmed.match(/github\.com[:/]([^/\s]+\/[^/\s]+?)(?:\.git)?\/?$/i);
  return match ? match[1].toLowerCase() : null;
}

function readOriginSlug(repoRoot) {
  try {
    const out = execFileSync("git", ["-C", repoRoot, "remote", "get-url", "origin"], {
      stdio: "pipe",
      encoding: "utf8",
      timeout: 2000,
    }).trim();
    return parseGithubSlugFromRemote(out);
  } catch {
    return null;
  }
}

function defaultFetchJsonSync(url, body) {
  const raw = execFileSync(
    "curl",
    ["-sf", "-X", "POST", url, "-H", "Content-Type: application/json", "-d", JSON.stringify(body)],
    { stdio: "pipe", encoding: "utf8", timeout: 2500 },
  );
  return JSON.parse(raw);
}

/**
 * Resolves the canonical set of Git roots allowed for mutations from sessionCwd.
 * Includes the session repo plus workspaces sharing the same orchestrator/component group.
 * Fails safe to [sessionRoot] when ukar-core is unreachable or returns an error.
 */
export function resolveAllowedRoots(sessionCwd, opts = {}) {
  if (Array.isArray(opts.allowedRoots)) {
    return [...new Set(opts.allowedRoots.map((r) => findGitRoot(r) || realpathOrResolved(r)).filter(Boolean))];
  }
  const sessionRoot = findGitRoot(sessionCwd);
  if (!sessionRoot) return [];

  const roots = new Set([sessionRoot]);
  const ukarBase = opts.ukarBase || DEFAULT_UKAR_BASE;
  const fetchJson = opts.fetchJson || defaultFetchJsonSync;

  try {
    const resolved = fetchJson(`${ukarBase}/tools/workspace.resolve-path`, { path: sessionRoot });
    const sessionWS = resolved?.workspace;
    if (!sessionWS || resolved?.disambiguation_required || !sessionWS.ID) {
      return [...roots];
    }
    const listResp = fetchJson(`${ukarBase}/tools/workspace.list`, {});
    const all = Array.isArray(listResp) ? listResp : (Array.isArray(listResp?.workspaces) ? listResp.workspaces : []);
    const groupParent = sessionWS.ParentWorkspaceID || sessionWS.ID;

    for (const ws of all) {
      if (!ws || !ws.ID) continue;
      const inGroup =
        ws.ID === sessionWS.ID ||
        ws.ID === groupParent ||
        ws.ParentWorkspaceID === groupParent;
      if (!inGroup) continue;
      for (const p of [ws.Directory, ws.GitRoot]) {
        if (typeof p === "string" && p.trim() !== "") {
          const r = findGitRoot(p) || realpathOrResolved(p);
          if (r) roots.add(r);
        }
      }
    }
  } catch {
    /* fail-safe: strictly allow only the session repository */
  }
  return [...roots];
}

function collectAllowedGithubRepos(allowedRoots, extraEnv) {
  const repos = new Set();
  for (const root of allowedRoots) {
    const slug = readOriginSlug(root);
    if (slug) repos.add(slug);
  }
  const rawExtra = extraEnv ?? process.env.UKAR_ALLOWED_CROSS_REPOS ?? "";
  for (const item of rawExtra.split(",")) {
    const slug = item.trim().replace(/\.git$/i, "").toLowerCase();
    if (slug) repos.add(slug);
  }
  return repos;
}

function isMutatingGitTail(tail) {
  const m = tail.match(/\bgit\s+(?:-[A-Za-z]\s+\S+\s+)*([a-z][a-z-]*)\b/);
  if (!m) return false;
  return GIT_MUTATING_SUBCMDS.has(m[1]);
}

/**
 * Extracts candidate target repo directories and mutating GitHub `--repo` targets from a shell command.
 */
export function parseCrossRepoTargets(cmd, sessionCwd = process.cwd()) {
  const targetDirs = [];
  const githubRepos = [];
  if (!cmd || typeof cmd !== "string") {
    return { targetDirs, githubRepos };
  }

  // 1. git -C <path> <subcmd>
  const gitCRe = /\bgit\s+-C\s+("([^"]+)"|'([^']+)'|([^\s;&|]+))\s+([a-z][a-z-]*)/g;
  for (const m of cmd.matchAll(gitCRe)) {
    const rawPath = m[2] ?? m[3] ?? m[4] ?? "";
    const subcmd = m[5] ?? "";
    if (rawPath && GIT_MUTATING_SUBCMDS.has(subcmd)) {
      targetDirs.push(resolvePath(sessionCwd, expandHome(rawPath)));
    }
  }

  // 2. cd <path> followed by a mutating command in the remaining segment
  const cdRe = /(?:^|[;&|(]\s*|&&\s*|\|\|\s*)cd\s+("([^"]+)"|'([^']+)'|([^\s;&|)]+))/g;
  for (const m of cmd.matchAll(cdRe)) {
    const rawPath = m[2] ?? m[3] ?? m[4] ?? "";
    if (!rawPath) continue;
    const tail = cmd.slice((m.index ?? 0) + m[0].length);
    if (isMutatingGitTail(tail) || MUTATING_BIN_RE.test(tail) || REDIRECT_WRITE_RE.test(tail)) {
      targetDirs.push(resolvePath(sessionCwd, expandHome(rawPath)));
    }
  }

  // 3. Mutating gh commands with explicit --repo / -R owner/repo
  for (const m of cmd.matchAll(GH_MUTATING_RE)) {
    const seg = m[0];
    const repoRe = /(?:--repo|-R)(?:\s+|=)("([^"]+)"|'([^']+)'|([^\s;&|]+))/g;
    for (const rm of seg.matchAll(repoRe)) {
      const slug = unquote(rm[2] ?? rm[3] ?? rm[4] ?? "").trim().replace(/\.git$/i, "").toLowerCase();
      if (slug && slug.includes("/")) {
        githubRepos.push(slug);
      }
    }
  }

  return { targetDirs, githubRepos };
}

function isInsideAnyRoot(targetRoot, allowedRoots) {
  return allowedRoots.some((r) => targetRoot === r || targetRoot.startsWith(r + PATH_SEP));
}

/**
 * Returns null if allowed, or an ASD-STE100 violation message when a mutation
 * targets a Git repository or GitHub repo outside the session workspace group.
 */
export function checkWorkspaceBoundary({ toolName, args = {}, cwd = process.cwd(), allowedRoots, allowedGithubRepos, ukarBase, fetchJson } = {}) {
  const effectiveAllowed = Array.isArray(allowedRoots)
    ? allowedRoots.map((r) => findGitRoot(r) || realpathOrResolved(r)).filter(Boolean)
    : resolveAllowedRoots(cwd, { ukarBase, fetchJson });

  if (effectiveAllowed.length === 0) return null;

  if (MUTATION_TOOLS.has(toolName)) {
    const filePath = typeof args?.file_path === "string" ? args.file_path : "";
    if (!filePath) return null;
    const targetAbs = resolvePath(cwd, expandHome(filePath));
    const targetRoot = findGitRoot(targetAbs);
    if (!targetRoot || isInsideAnyRoot(targetRoot, effectiveAllowed)) return null;
    return (
      `Cross-workspace mutation blocked: ${targetAbs} belongs to Git repository ${targetRoot}, ` +
      `which is outside the session workspace group (${effectiveAllowed.join(", ")}). ` +
      `Only the session workspace and its registered orchestrator/component group may be modified.`
    );
  }

  if (SHELL_TOOLS.has(toolName)) {
    const cmd = typeof args?.command === "string" ? args.command : "";
    if (!cmd) return null;
    const { targetDirs, githubRepos } = parseCrossRepoTargets(cmd, cwd);

    for (const dir of targetDirs) {
      const targetRoot = findGitRoot(dir);
      if (targetRoot && !isInsideAnyRoot(targetRoot, effectiveAllowed)) {
        return (
          `Cross-workspace shell mutation blocked: target repository ${targetRoot} is outside ` +
          `the session workspace group (${effectiveAllowed.join(", ")}).`
        );
      }
    }

    if (githubRepos.length > 0) {
      const allowedGH = allowedGithubRepos instanceof Set
        ? allowedGithubRepos
        : Array.isArray(allowedGithubRepos)
          ? new Set(allowedGithubRepos.map((s) => s.trim().toLowerCase()))
          : collectAllowedGithubRepos(effectiveAllowed);
      for (const slug of githubRepos) {
        if (!allowedGH.has(slug)) {
          return (
            `Cross-repository GitHub mutation blocked: --repo ${slug} is outside the session ` +
            `workspace group. Set UKAR_ALLOWED_CROSS_REPOS for explicitly approved external targets.`
          );
        }
      }
    }
  }

  return null;
}
