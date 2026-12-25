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

const MUTATION_TOOLS = new Set(["Write", "Edit", "MultiEdit", "NotebookEdit"]);
const SHELL_TOOLS = new Set(["Bash", "bash", "shell", "Shell"]);

const GIT_MUTATING_SUBCMDS = new Set([
  "add", "am", "apply", "branch", "checkout", "cherry-pick", "clean", "commit",
  "merge", "mv", "push", "rebase", "reset", "restore", "revert", "rm", "stash",
  "switch", "tag", "worktree",
]);

const GIT_VALUE_FLAGS = new Set([
  "-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env",
  "--super-prefix", "--exec-path",
]);

const GH_MUTATING_SUBCMDS = {
  pr: new Set(["create", "merge", "edit", "close", "reopen", "comment", "review", "ready", "lock", "unlock", "update-branch"]),
  repo: new Set(["create", "delete", "edit", "rename", "archive", "unarchive", "sync"]),
  release: new Set(["create", "delete", "edit", "upload", "delete-asset"]),
  issue: new Set(["create", "close", "reopen", "edit", "comment", "delete", "transfer", "lock", "unlock", "pin", "unpin"]),
  workflow: new Set(["run", "enable", "disable"]),
};

const GH_VALUE_FLAGS = new Set(["-R", "--repo", "--hostname", "-H", "--jq", "-q", "--template", "-t", "--body", "-b", "--title", "-T"]);

const ALWAYS_MUTATING_BINS = new Set([
  "rm", "mv", "cp", "chmod", "chown", "touch", "mkdir", "rmdir", "ln",
  "truncate", "tee", "dd", "install", "patch", "unzip",
]);

const GO_READONLY_SUBCMDS = new Set(["test", "vet", "list", "doc", "version", "env"]);
const NPM_READONLY_SUBCMDS = new Set(["test", "t", "ls", "list", "view", "info", "outdated", "--version", "-v"]);
const CARGO_READONLY_SUBCMDS = new Set(["test", "check", "clippy", "metadata", "tree", "--version", "-V"]);
const INTERPRETER_BINS = new Set(["python", "python3", "node"]);
const INPLACE_BINS = new Set(["sed", "perl", "ruby"]);
const WRAPPER_BINS = new Set(["sudo", "env", "command", "exec", "nohup"]);

/**
 * Normalizes UKAR_ADDR (host:port, :port, port, [::1]:port, or full URL) into an HTTP base URL.
 */
export function normalizeUkarBase(addr) {
  const raw = String(addr ?? "").trim().replace(/\/+$/, "");
  if (!raw) return "http://127.0.0.1:6583";
  if (/^https?:\/\//i.test(raw)) return raw;
  if (raw.startsWith("[")) return `http://${raw}`;
  if (raw.startsWith(":")) return `http://127.0.0.1${raw}`;
  if (/^\d+$/.test(raw)) return `http://127.0.0.1:${raw}`;
  if (raw.includes(":") && raw.indexOf(":") !== raw.lastIndexOf(":")) {
    return `http://[${raw}]:6583`;
  }
  return `http://${raw}`;
}

function defaultUkarBase() {
  return normalizeUkarBase(process.env.UKAR_ADDR);
}

function expandHome(p) {
  if (p === "~" || p.startsWith("~/")) {
    return homedir() + p.slice(1);
  }
  return p;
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

function defaultFetchJsonSync(url, body, method = "POST") {
  const args = ["-sf", "-X", method, url];
  const token = process.env.UKAR_API_TOKEN;
  if (token) {
    args.push("-H", `Authorization: Bearer ${token}`);
  }
  if (method !== "GET" && body !== undefined) {
    args.push("-H", "Content-Type: application/json", "-d", JSON.stringify(body));
  }
  const raw = execFileSync("curl", args, {
    stdio: "pipe",
    encoding: "utf8",
    timeout: 2500,
  });
  return JSON.parse(raw);
}

const ENV_VALUE_FLAGS = new Set(["-u", "--unset", "-C", "--chdir", "-S", "--split-string"]);
const DEFAULT_ROOTS_CACHE_TTL_MS = 15_000;
const allowedRootsCache = new Map();

/** Clears the in-process allowed-roots TTL cache (intended for tests). */
export function clearAllowedRootsCache() {
  allowedRootsCache.clear();
}

/**
 * Resolves the canonical set of Git roots allowed for mutations from sessionCwd.
 * Includes the session repo plus workspaces sharing the same orchestrator/component group.
 * Caches successful resolutions for a short TTL (15s by default) to avoid 1+1+N sync curls
 * on every hook call. Fails safe to [sessionRoot] when ukar-core is unreachable or errors.
 */
export function resolveAllowedRoots(sessionCwd, opts = {}) {
  if (Array.isArray(opts.allowedRoots)) {
    return [...new Set(opts.allowedRoots.map((r) => findGitRoot(r) || realpathOrResolved(r)).filter(Boolean))];
  }
  const sessionRoot = findGitRoot(sessionCwd);
  if (!sessionRoot) return [];

  const roots = new Set([sessionRoot]);
  const ukarBase = opts.ukarBase ? normalizeUkarBase(opts.ukarBase) : defaultUkarBase();
  const fetchJson = opts.fetchJson || defaultFetchJsonSync;
  const ttlMs = typeof opts.cacheTtlMs === "number" ? opts.cacheTtlMs : DEFAULT_ROOTS_CACHE_TTL_MS;
  const useCache = !opts.fetchJson && ttlMs > 0 || opts.useCache === true;
  const cacheKey = `${ukarBase}|${sessionRoot}`;

  if (useCache) {
    const hit = allowedRootsCache.get(cacheKey);
    if (hit && Date.now() < hit.expiresAt) {
      return [...hit.roots];
    }
  }

  try {
    const resolved = fetchJson(`${ukarBase}/tools/workspace.resolve-path`, { path: sessionRoot }, "POST");
    const sessionWS = resolved?.workspace;
    if (!sessionWS || resolved?.disambiguation_required || !sessionWS.ID) {
      return [...roots];
    }
    const listResp = fetchJson(`${ukarBase}/tools/workspace.list`, undefined, "GET");
    const all = Array.isArray(listResp)
      ? listResp
      : (Array.isArray(listResp?.workspaces) ? listResp.workspaces : []);
    const groupParent = sessionWS.ParentWorkspaceID || sessionWS.ID;

    for (const item of all) {
      const itemID = item?.id ?? item?.ID;
      if (!itemID) continue;
      let ws = null;
      try {
        ws = fetchJson(`${ukarBase}/tools/workspace.info`, { id: itemID }, "POST");
      } catch {
        continue;
      }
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
    const result = [...roots];
    if (useCache) {
      allowedRootsCache.set(cacheKey, { roots: result, expiresAt: Date.now() + ttlMs });
    }
    return result;
  } catch {
    allowedRootsCache.delete(cacheKey);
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

/**
 * Splits a shell command into sequential segments at unquoted newlines, `;`, `&&`, `||`, `|`, `(`, `)`.
 * Each entry is `{ tokens: string[], hasWriteRedirect: boolean, depthDelta: number }`.
 */
function splitShellSegments(cmd) {
  const segments = [];
  let tokens = [];
  let cur = "";
  let hasCur = false;
  let hasWriteRedirect = false;
  let quote = null;

  const flushToken = () => {
    if (hasCur) {
      tokens.push(cur);
      cur = "";
      hasCur = false;
    }
  };
  const flushSegment = (depthDelta = 0) => {
    flushToken();
    if (tokens.length > 0 || hasWriteRedirect || depthDelta !== 0) {
      segments.push({ tokens, hasWriteRedirect, depthDelta });
      tokens = [];
      hasWriteRedirect = false;
    }
  };

  for (let i = 0; i < cmd.length; i++) {
    const ch = cmd[i];
    const next = cmd[i + 1];

    if (quote === "'") {
      if (ch === "'") quote = null;
      else cur += ch;
      hasCur = true;
      continue;
    }
    if (quote === '"') {
      if (ch === "\\" && next !== undefined) {
        cur += next;
        i++;
      } else if (ch === '"') {
        quote = null;
      } else {
        cur += ch;
      }
      hasCur = true;
      continue;
    }

    if (ch === "\\" && next !== undefined) {
      cur += next;
      hasCur = true;
      i++;
      continue;
    }
    if (ch === "'" || ch === '"') {
      quote = ch;
      hasCur = true;
      continue;
    }
    if (ch === "\n" || ch === ";") {
      flushSegment(0);
      continue;
    }
    if ((ch === "&" && next === "&") || (ch === "|" && next === "|")) {
      flushSegment(0);
      i++;
      continue;
    }
    if (ch === "|") {
      flushSegment(0);
      continue;
    }
    if (ch === "(") {
      flushSegment(1);
      continue;
    }
    if (ch === ")") {
      flushSegment(-1);
      continue;
    }
    if (ch === ">") {
      const prev = i > 0 ? cmd[i - 1] : "";
      const isFdDup = next === "&" && (cmd[i + 2] === "1" || cmd[i + 2] === "2");
      const isCombinedWrite = prev === "&"; // bash `&> file` or `&>> file`
      if (!isFdDup) {
        let j = next === ">" ? i + 2 : i + 1;
        while (j < cmd.length && (cmd[j] === " " || cmd[j] === "\t")) j++;
        if (!cmd.slice(j).startsWith("/dev/null")) {
          hasWriteRedirect = true;
        }
      }
      if (isCombinedWrite && cur.endsWith("&")) {
        cur = cur.slice(0, -1);
        if (cur === "") hasCur = false;
      }
      flushToken();
      if (next === ">" || next === "&") i++;
      continue;
    }
    if (ch === " " || ch === "\t" || ch === "\r") {
      flushToken();
      continue;
    }
    cur += ch;
    hasCur = true;
  }
  flushSegment(0);
  return segments;
}

function stripWrappersWithDir(tokens, activeDir) {
  let i = 0;
  let dir = activeDir;
  while (i < tokens.length) {
    const t = tokens[i];
    if (/^[A-Za-z_][A-Za-z0-9_]*=/.test(t)) {
      i++;
      continue;
    }
    const base = basename(t);
    if (WRAPPER_BINS.has(base)) {
      i++;
      // Skip wrapper flags; for `env -C/--chdir <dir>`, update activeDir instead of dropping it (MEDIUM-2).
      while (i < tokens.length && tokens[i].startsWith("-")) {
        const flag = tokens[i];
        i++;
        if (base === "env") {
          if ((flag === "-C" || flag === "--chdir") && i < tokens.length) {
            dir = resolvePath(dir, expandHome(tokens[i++]));
            continue;
          }
          if (flag.startsWith("--chdir=")) {
            dir = resolvePath(dir, expandHome(flag.slice("--chdir=".length)));
            continue;
          }
          if (flag.startsWith("-C") && flag.length > 2) {
            dir = resolvePath(dir, expandHome(flag.slice(2)));
            continue;
          }
          if (ENV_VALUE_FLAGS.has(flag) && i < tokens.length) {
            i++;
          }
        } else if (base === "sudo" && flag === "-u" && i < tokens.length) {
          i++;
        }
      }
      continue;
    }
    break;
  }
  return { tokens: tokens.slice(i), dir };
}

function analyzeGitSegment(tokens, activeDir) {
  let gitDir = null;
  let workTree = null;
  let subcmd = "";

  for (let i = 1; i < tokens.length; i++) {
    const t = tokens[i];
    if (t === "-C" && i + 1 < tokens.length) {
      gitDir = resolvePath(activeDir, expandHome(tokens[++i]));
      continue;
    }
    if (t.startsWith("-C") && t.length > 2) {
      gitDir = resolvePath(activeDir, expandHome(t.slice(2)));
      continue;
    }
    if (t === "--work-tree" && i + 1 < tokens.length) {
      workTree = resolvePath(activeDir, expandHome(tokens[++i]));
      continue;
    }
    if (t.startsWith("--work-tree=")) {
      workTree = resolvePath(activeDir, expandHome(t.slice("--work-tree=".length)));
      continue;
    }
    if (t === "--git-dir" && i + 1 < tokens.length) {
      gitDir = resolvePath(activeDir, expandHome(tokens[++i]));
      continue;
    }
    if (t.startsWith("--git-dir=")) {
      gitDir = resolvePath(activeDir, expandHome(t.slice("--git-dir=".length)));
      continue;
    }
    if (GIT_VALUE_FLAGS.has(t) && i + 1 < tokens.length) {
      i++;
      continue;
    }
    if (t.startsWith("-")) {
      continue;
    }
    subcmd = t;
    break;
  }

  if (!subcmd || !GIT_MUTATING_SUBCMDS.has(subcmd)) return [];
  const targets = [gitDir || activeDir];
  if (workTree) targets.push(workTree);
  return targets;
}

function analyzeGhSegment(tokens) {
  const repos = [];
  const positionals = [];

  for (let i = 1; i < tokens.length; i++) {
    const t = tokens[i];
    if ((t === "-R" || t === "--repo") && i + 1 < tokens.length) {
      repos.push(tokens[++i]);
      continue;
    }
    if (t.startsWith("--repo=")) {
      repos.push(t.slice("--repo=".length));
      continue;
    }
    if (t.startsWith("-R") && t.length > 2 && !t.startsWith("-R-")) {
      repos.push(t.slice(2));
      continue;
    }
    if (GH_VALUE_FLAGS.has(t) && i + 1 < tokens.length) {
      i++;
      continue;
    }
    if (t.startsWith("-")) {
      continue;
    }
    positionals.push(t);
  }

  if (repos.length === 0 || positionals.length < 2) return [];
  const group = positionals[0].toLowerCase();
  const action = positionals[1].toLowerCase();
  const allowedActions = GH_MUTATING_SUBCMDS[group];
  if (!allowedActions || !allowedActions.has(action)) return [];

  return repos
    .map((r) => r.trim().replace(/\.git$/i, "").toLowerCase())
    .filter((slug) => slug.includes("/"));
}

function isMutatingBinSegment(tokens) {
  if (tokens.length === 0) return false;
  const bin = basename(tokens[0]);
  const rest = tokens.slice(1);

  if (ALWAYS_MUTATING_BINS.has(bin)) return true;
  if (bin === "tar") {
    return !rest.some((a) => a === "-t" || a === "--list" || /^-[A-Za-z]*t/.test(a));
  }
  if (INPLACE_BINS.has(bin)) {
    return rest.some((a) => a === "-i" || a === "--in-place" || /^-[A-Za-z]*i/.test(a));
  }
  if (bin === "go") {
    const sub = rest.find((a) => !a.startsWith("-")) || "";
    return sub !== "" && !GO_READONLY_SUBCMDS.has(sub);
  }
  if (bin === "npm") {
    const sub = rest[0] || "";
    return sub !== "" && !NPM_READONLY_SUBCMDS.has(sub);
  }
  if (bin === "cargo") {
    const sub = rest[0] || "";
    return sub !== "" && !CARGO_READONLY_SUBCMDS.has(sub);
  }
  if (INTERPRETER_BINS.has(bin)) {
    const hasInlineCode = rest.some((a) =>
      a === "-e" || a === "--eval" || a === "-p" || a === "--print" || a === "-c" ||
      a.startsWith("-e") || a.startsWith("--eval=") || a.startsWith("-p") || a.startsWith("--print=") || a.startsWith("-c")
    );
    if (rest.includes("--version") || rest.includes("-V")) {
      return false;
    }
    if (bin === "node" && !hasInlineCode && (rest.includes("-v") || rest.includes("--test"))) {
      return false;
    }
    if (bin.startsWith("python") && !hasInlineCode && rest[0] === "-m" && rest[1] === "pytest") {
      return false;
    }
    return true;
  }
  return false;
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

  const segments = splitShellSegments(cmd);
  const dirStack = [];
  let activeDir = sessionCwd;

  for (const seg of segments) {
    if (seg.depthDelta > 0) {
      dirStack.push(activeDir);
      continue;
    }
    if (seg.depthDelta < 0) {
      activeDir = dirStack.pop() ?? sessionCwd;
      continue;
    }
    const { tokens, dir: segDir } = stripWrappersWithDir(seg.tokens, activeDir);
    if (tokens.length === 0) {
      if (seg.hasWriteRedirect) targetDirs.push(segDir);
      continue;
    }
    const bin = basename(tokens[0]);
    if (bin === "cd") {
      const dest = tokens[1] ? expandHome(tokens[1]) : homedir();
      activeDir = resolvePath(segDir, dest);
      continue;
    }
    if (bin === "git") {
      targetDirs.push(...analyzeGitSegment(tokens, segDir));
      if (seg.hasWriteRedirect) targetDirs.push(segDir);
      continue;
    }
    if (bin === "gh") {
      githubRepos.push(...analyzeGhSegment(tokens));
      if (seg.hasWriteRedirect) targetDirs.push(segDir);
      continue;
    }
    if (seg.hasWriteRedirect || isMutatingBinSegment(tokens)) {
      targetDirs.push(segDir);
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
    const filePath = typeof args?.file_path === "string"
      ? args.file_path
      : (typeof args?.notebook_path === "string" ? args.notebook_path : "");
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
