#!/usr/bin/env node
/**
 * Memory index watch (CD-MEMORY-OLLAMA-OPTIMIZER): a SessionStart hook that says, in one line, when the memory index needs a rebuild.
 *
 * It reads the files of the memory folder that Claude Code keeps for the project, and it keeps no state: no marker, no cache.
 * A rebuild makes the condition false, so the warning goes away by itself, and a change that did not pass through the Write
 * or Edit tools is seen too. It starts no process, uses no network address, calls no model and no core, and writes no file.
 * Fail-open: any error ends in silence and exit 0, so a session never waits for it.
 *
 * A rebuild is due when the index has more than 90% of its token budget, or a line over 120 characters, or a memory file with
 * no line in the index. The tokens are the characters divided by 4, rounded up, as in internal/domain/memoryindex.
 * The two shapes of a line are read as in Links of that package: [label](file.md) and "- file.md".
 */
import { readFileSync, readdirSync, realpathSync, statSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

export const BUDGET_TOKENS = 2400;
export const WARN_SHARE = 0.9;
export const MAX_LINE_CHARS = 120;
export const INDEX_FILE = "MEMORY.md";

const LINK_TARGET = /\]\(([^)\s/\\:]+\.md)\)/g;
const PLAIN_TARGET = /^\s*[-*]\s+([^\s/\\:()[\]]+\.md)(?:\s|$)/;

/** The folder of the memory of a project root: the root with every character that is not an ASCII letter or digit turned into a hyphen. */
export function memoryDir(root, claudeDir = defaultClaudeDir()) {
  return join(claudeDir, "projects", String(root).replace(/[^A-Za-z0-9]/g, "-"), "memory");
}

function defaultClaudeDir() {
  return process.env.CLAUDE_CONFIG_DIR || join(homedir(), ".claude");
}

function isDir(path) {
  try {
    return statSync(path).isDirectory();
  } catch {
    return false;
  }
}

/**
 * The memory folder of the project: the one of the first root in the list that has a memory folder.
 * No folder above a root is tried: a parent folder is another project, and its memory is not the memory of this one.
 */
export function findMemoryDir(roots, claudeDir = defaultClaudeDir()) {
  for (const root of roots) {
    if (!root) continue;
    const candidate = memoryDir(root, claudeDir);
    if (isDir(candidate)) return candidate;
  }
  return "";
}

/** The files that the lines of an index point to, in either shape. */
export function linkedFiles(index) {
  const out = new Set();
  for (const line of index.split("\n")) {
    const links = [...line.matchAll(LINK_TARGET)].map((m) => m[1]);
    if (links.length > 0) {
      links.forEach((f) => out.add(f));
    } else {
      const plain = PLAIN_TARGET.exec(line);
      if (plain) out.add(plain[1]);
    }
  }
  return out;
}

/** Reads a memory folder and says what a rebuild would fix. Null when the folder has no index. */
export function inspect(dir) {
  let index;
  try {
    index = readFileSync(join(dir, INDEX_FILE), "utf8");
  } catch {
    return null;
  }
  const linked = linkedFiles(index);
  const files = readdirSync(dir).filter((n) => n.endsWith(".md") && n !== INDEX_FILE && !n.startsWith("."));
  return {
    tokens: Math.ceil([...index].length / 4),
    longLines: index.split("\n").filter((l) => [...l].length > MAX_LINE_CHARS).length,
    missing: files.filter((n) => !linked.has(n)).length,
  };
}

/** The warning line, or an empty text when no rebuild is due. */
export function warning(state) {
  if (!state) return "";
  const reasons = [];
  if (state.tokens > WARN_SHARE * BUDGET_TOKENS) {
    reasons.push(`${state.tokens} of ${BUDGET_TOKENS} tokens, ${Math.round((100 * state.tokens) / BUDGET_TOKENS)}%`);
  }
  if (state.longLines > 0) reasons.push(`${state.longLines} ${state.longLines === 1 ? "line is" : "lines are"} over ${MAX_LINE_CHARS} characters`);
  if (state.missing > 0) reasons.push(`${state.missing} memory ${state.missing === 1 ? "file has" : "files have"} no line in the index`);
  if (reasons.length === 0) return "";
  return `Memory index: a rebuild is due (${reasons.join("; ")}). Run memory_index-rebuild without confirm, read the dry run, then confirm.`;
}

function payload() {
  try {
    return JSON.parse(readFileSync("/dev/stdin", "utf8"));
  } catch {
    return {};
  }
}

function main() {
  try {
    const dir = findMemoryDir([process.env.CLAUDE_PROJECT_DIR, payload().cwd, process.cwd()]);
    const line = dir ? warning(inspect(dir)) : "";
    if (line) {
      process.stdout.write(JSON.stringify({ hookSpecificOutput: { hookEventName: "SessionStart", additionalContext: line } }));
    }
  } catch {
    /* fail-open: a hook never blocks a session */
  }
}

function isMain() {
  try {
    return Boolean(process.argv[1]) && realpathSync(process.argv[1]) === realpathSync(fileURLToPath(import.meta.url));
  } catch {
    return false;
  }
}

if (isMain()) main();
