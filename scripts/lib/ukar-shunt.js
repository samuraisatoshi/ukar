/**
 * UKAR native large-file read shunt (CD-SHUNT-NATIVE-01).
 * Client-neutral policy helper shared by Claude Code, OpenCode, and harness hooks.
 *
 * Blocks (or warns on) unbounded reads of files larger than UKAR_SHUNT_MIN_LINES
 * (default 350) and redirects callers to doc_summarize, file_read-section,
 * domainmap_rag-search, or ranged file_read (offset/limit).
 */

import { openSync, readSync, closeSync, statSync } from "node:fs";
import { homedir } from "node:os";
import { resolve as resolvePath } from "node:path";

export const DEFAULT_SHUNT_MIN_LINES = 350;

const VALID_MODES = new Set(["block", "warn", "off"]);
const FILE_READ_TOOL_RE = /(?:^|[._-])file[_-]?read$/i;
const BASH_READ_CMD_RE = /^\s*(?:sudo\s+)?(cat|head|tail|less|more|bat)\b([\s\S]*)$/;
const TARGETED_FLAG_RE = /(?:^|\s)(?:-[nc]\s*\d+|--(?:lines|bytes)(?:=|\s+)\S+)/;
const READ_BUF_BYTES = 64 * 1024;

/**
 * Resolve shunt configuration from environment variables.
 * UKAR_RECOVERY_MODE=1 always forces mode to "off".
 */
export function resolveShuntConfig(env = process.env) {
  const rawLines = String(env?.UKAR_SHUNT_MIN_LINES ?? "").trim();
  const parsedLines = /^\d+$/.test(rawLines) ? Number.parseInt(rawLines, 10) : 0;
  const minLines = parsedLines > 0 ? parsedLines : DEFAULT_SHUNT_MIN_LINES;

  if (String(env?.UKAR_RECOVERY_MODE ?? "") === "1") {
    return { mode: "off", minLines };
  }
  const rawMode = String(env?.UKAR_SHUNT_MODE ?? "block").trim().toLowerCase();
  const mode = VALID_MODES.has(rawMode) ? rawMode : "block";
  return { mode, minLines };
}

/**
 * Count lines in a regular file via streaming byte scan.
 * Returns null if the file does not exist, is not a regular file, or cannot be read.
 */
export function countFileLines(filePath) {
  let fd;
  try {
    const st = statSync(filePath);
    if (!st.isFile()) return null;
    if (st.size === 0) return 0;

    fd = openSync(filePath, "r");
    const buf = Buffer.allocUnsafe(READ_BUF_BYTES);
    let newlines = 0;
    let lastByte = 0;
    let bytesRead = 0;
    while ((bytesRead = readSync(fd, buf, 0, buf.length, null)) > 0) {
      for (let i = 0; i < bytesRead; i++) {
        if (buf[i] === 0x0a) newlines++;
      }
      lastByte = buf[bytesRead - 1];
    }
    return lastByte === 0x0a ? newlines : newlines + 1;
  } catch {
    return null;
  } finally {
    if (fd !== undefined) {
      try { closeSync(fd); } catch { /* ignore */ }
    }
  }
}

function expandAndResolve(rawPath, cwd) {
  const expanded = rawPath === "~" || rawPath.startsWith("~/")
    ? homedir() + rawPath.slice(1)
    : rawPath;
  return resolvePath(cwd || process.cwd(), expanded);
}

function splitTokens(str) {
  const tokens = [];
  const re = /'([^']*)'|"([^"]*)"|(\S+)/g;
  let m;
  while ((m = re.exec(str)) !== null) {
    tokens.push(m[1] ?? m[2] ?? m[3]);
  }
  return tokens;
}

/**
 * Inspect a shell command for an unbounded read of a file exceeding minLines.
 * Returns { path, lines } or null if piped, redirected, targeted, or under threshold.
 */
export function extractUnboundedBashReadTarget(command, cwd = process.cwd(), minLines = DEFAULT_SHUNT_MIN_LINES) {
  if (typeof command !== "string" || command.trim() === "") return null;
  // Piped or redirected commands do not dump the full file into model context.
  if (command.includes("|") || command.includes(">")) return null;
  const match = BASH_READ_CMD_RE.exec(command);
  if (!match) return null;

  const [, cmdName, rest] = match;
  if ((cmdName === "head" || cmdName === "tail") && TARGETED_FLAG_RE.test(rest)) {
    return null;
  }

  for (const tok of splitTokens(rest)) {
    if (!tok || tok.startsWith("-") || tok === "--") continue;
    const abs = expandAndResolve(tok, cwd);
    const lines = countFileLines(abs);
    if (lines !== null && lines > minLines) {
      return { path: abs, lines };
    }
  }
  return null;
}

/** Format the ASD-STE100 redirect message for a large unbounded read. */
export function formatShuntMessage(lines, minLines) {
  return (
    `Blocked unbounded read: file has ${lines} lines (limit: ${minLines}). ` +
    "Use mcp__ukar-code__doc_summarize (type overview, sections, or fit with need), " +
    "mcp__ukar-code__file_read-section, mcp__ukar-code__domainmap_rag-search, " +
    "or mcp__ukar-code__file_read with offset and limit. " +
    "Set UKAR_SHUNT_MODE=warn or off to override."
  );
}

/**
 * Check if a tool call is an unbounded read of a file larger than minLines.
 * Returns { path, lines, minLines, message } or null when allowed.
 */
export function evaluateShuntRead({ toolName, args, cwd, env = process.env } = {}) {
  const cfg = resolveShuntConfig(env);
  if (cfg.mode === "off") return null;

  const name = String(toolName || "");
  if (name === "Read" || FILE_READ_TOOL_RE.test(name)) {
    const hasOffset = typeof args?.offset === "number" ? args.offset >= 1 : args?.offset != null;
    const hasLimit = typeof args?.limit === "number" ? args.limit >= 1 : args?.limit != null;
    if (hasOffset || hasLimit) return null;

    const rawPath = typeof args?.path === "string"
      ? args.path
      : (typeof args?.file_path === "string" ? args.file_path : "");
    if (!rawPath) return null;

    const abs = expandAndResolve(rawPath, cwd);
    const lines = countFileLines(abs);
    if (lines === null || lines <= cfg.minLines) return null;

    return {
      path: abs,
      lines,
      minLines: cfg.minLines,
      message: formatShuntMessage(lines, cfg.minLines),
    };
  }

  if (name === "Bash") {
    const cmd = typeof args?.command === "string" ? args.command : "";
    const hit = extractUnboundedBashReadTarget(cmd, cwd, cfg.minLines);
    if (!hit) return null;
    return {
      path: hit.path,
      lines: hit.lines,
      minLines: cfg.minLines,
      message: formatShuntMessage(hit.lines, cfg.minLines),
    };
  }

  return null;
}
