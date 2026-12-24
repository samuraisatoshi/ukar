/**
 * Tool-name spellings by host — JS twin of internal/domain/toolname (Go).
 * Claude Code writes mcp__<server>__<tool>; OpenCode V2 writes <server>_<tool>.
 * Both implementations are checked against internal/domain/toolname/testdata/vectors.json.
 * Rule doc: docs/oracle-guides/oracle-guide-tool-names-by-host.md
 */

const CLAUDE_PREFIX = "mcp__";
const SERVER_RE = /^[A-Za-z0-9-]+$/;
const TOOL_RE = /^[A-Za-z0-9][A-Za-z0-9_-]*$/;
// A Claude Code tool name inside free text; the lookahead keeps globs (file_*) out.
const CLAUDE_NAME_IN_TEXT_RE = /mcp__[A-Za-z0-9-]+__[A-Za-z0-9][A-Za-z0-9_-]*(?![A-Za-z0-9_*-])(?! \(OpenCode: )/g;

function split(rest, separator) {
  const at = rest.indexOf(separator);
  return at < 0 ? null : [rest.slice(0, at), rest.slice(at + separator.length)];
}

/** Reads either spelling; returns {server, tool} or throws — a name is never guessed. */
export function parseToolName(name) {
  if (typeof name !== "string") throw new Error(`toolname: not a recognised MCP tool name: ${String(name)}`);
  const parts = name.startsWith(CLAUDE_PREFIX)
    ? split(name.slice(CLAUDE_PREFIX.length), "__")
    : split(name, "_");
  if (!parts || !SERVER_RE.test(parts[0]) || !TOOL_RE.test(parts[1])) {
    throw new Error(`toolname: not a recognised MCP tool name: ${JSON.stringify(name)}`);
  }
  return { server: parts[0], tool: parts[1] };
}

/** Writes a parsed reference the way `host` ('claude-code' | 'opencode') does. */
export function formatToolName({ server, tool }, host) {
  if (host === "claude-code") return `${CLAUDE_PREFIX}${server}__${tool}`;
  if (host === "opencode") return `${server}_${tool}`;
  throw new Error(`toolname: unknown host ${JSON.stringify(host)}`);
}

/** One name -> both spellings. */
export function spellBoth(name) {
  const ref = parseToolName(name);
  return { claudeCode: formatToolName(ref, "claude-code"), opencode: formatToolName(ref, "opencode") };
}

/**
 * Appends the OpenCode spelling after every Claude Code tool name in a message,
 * so one gate message is usable in either host. Idempotent; text it does not
 * recognise is left untouched.
 */
export function annotateToolNames(text) {
  if (typeof text !== "string") return text;
  return text.replace(CLAUDE_NAME_IN_TEXT_RE, (name) => {
    try {
      return `${name} (OpenCode: ${spellBoth(name).opencode})`;
    } catch {
      return name;
    }
  });
}
