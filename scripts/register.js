#!/usr/bin/env node
/**
 * UKAR Register — install MCP servers + guardrail hooks in .claude/settings.json
 *
 * Usage:
 *   node scripts/register.js [--global] [--workspace] [--dry-run] [--remove]
 *
 * Flags:
 *   --global     target ~/.claude/settings.json (default)
 *   --workspace  target <project>/.claude/settings.json
 *   --dry-run    print changes without writing
 *   --remove     remove UKAR entries instead of adding
 *
 * Idempotent: safe to run multiple times.
 */

import { readFileSync, writeFileSync, mkdirSync } from "node:fs";
import { resolve, dirname } from "node:path";
import { homedir } from "node:os";
import { fileURLToPath } from "node:url";

const __dir = dirname(fileURLToPath(import.meta.url));
const PROJECT_ROOT = resolve(__dir, "..");
const NODE_BIN = process.execPath;

// ── Flags ─────────────────────────────────────────────────────────────────────

const args = process.argv.slice(2);
const DRY_RUN = args.includes("--dry-run");
const REMOVE = args.includes("--remove");
const WORKSPACE = args.includes("--workspace");

const settingsPath = WORKSPACE
  ? resolve(PROJECT_ROOT, ".claude", "settings.json")
  : resolve(homedir(), ".claude", "settings.json");

// ── MCP server definitions ────────────────────────────────────────────────────

const MCP_SERVERS = {
  "ukar-code": {
    command: NODE_BIN,
    args: [resolve(PROJECT_ROOT, "ukar-mcp", "dist", "index-code.js")],
    env: { UKAR_CORE_URL: "http://127.0.0.1:6583" },
  },
  "ukar-infra": {
    command: NODE_BIN,
    args: [resolve(PROJECT_ROOT, "ukar-mcp", "dist", "index-infra.js")],
    env: { UKAR_CORE_URL: "http://127.0.0.1:6583" },
  },
  "ukar-data": {
    command: NODE_BIN,
    args: [resolve(PROJECT_ROOT, "ukar-mcp", "dist", "index-data.js")],
    env: { UKAR_CORE_URL: "http://127.0.0.1:6583" },
  },
  "ukar-kanban": {
    command: NODE_BIN,
    args: [resolve(PROJECT_ROOT, "ukar-mcp", "dist", "index-kanban.js")],
    env: { UKAR_CORE_URL: "http://127.0.0.1:6583" },
  },
};

// ── Hook definitions ──────────────────────────────────────────────────────────

const GUARDRAILS_PATH = resolve(PROJECT_ROOT, "scripts", "hooks", "guardrails.js");
const KANBAN_GATE_PATH = resolve(PROJECT_ROOT, "scripts", "hooks", "kanban-gate-check.js");
const ICG_GATE_PATH = resolve(PROJECT_ROOT, "scripts", "hooks", "icg-gate-check.js");
const DOMAINMAP_SYNC_PATH = resolve(PROJECT_ROOT, "scripts", "hooks", "domainmap-sync.js");
const SESSION_CONTEXT_PATH = resolve(PROJECT_ROOT, "scripts", "hooks", "ukar-session-context.js");
const START_UKAR_PATH = resolve(PROJECT_ROOT, "scripts", "start-ukar.sh");
const A2A_SESSION_PATH = resolve(PROJECT_ROOT, "scripts", "hooks", "a2a-session.js");
const A2A_RECEIVE_PATH = resolve(PROJECT_ROOT, "scripts", "hooks", "a2a-receive.js");
const A2A_STOP_PATH = resolve(PROJECT_ROOT, "scripts", "hooks", "a2a-stop.js");
const SKILL_TELEMETRY_PATH = resolve(PROJECT_ROOT, "scripts", "hooks", "ukar-skill-telemetry.js");
const RUNBOOKFORGE_OBSERVE_PATH = resolve(PROJECT_ROOT, "scripts", "hooks", "runbookforge-observe.js");
const PRECOMPACT_PATH = resolve(PROJECT_ROOT, "scripts", "hooks", "ukar-precompact.js");

// CD-755: identify a hook by its stable script path (last .js/.sh token), so the
// volatile NODE_BIN prefix (homebrew vs fnm) never creates duplicate registrations.
function hookScript(command) {
  const m = /(\S+\.(?:js|sh))(?:\s|$)/.exec(command || "");
  return m ? m[1] : (command || "");
}

const HOOKS_TO_ADD = [
  // Auto-start ukar-core before any UKAR MCP tool call
  {
    matcher: "mcp__ukar-*",
    command:
      `UKAR_PORT="\${UKAR_ADDR##*:}"; UKAR_PORT="\${UKAR_PORT:-6583}"; ` +
      `lsof -ti :"\$UKAR_PORT" >/dev/null 2>&1 || { ${START_UKAR_PATH} --daemon; }; exit 0`,
    statusMessage: "Ensuring ukar-core is running...",
    async: false,
  },
  // Guardrails: block policy violations
  {
    matcher: "*",
    command: `${NODE_BIN} ${GUARDRAILS_PATH}`,
    statusMessage: "UKAR guardrails check...",
    async: false,
  },
  // Kanban gate: require active card for code mutations
  {
    matcher: "Write",
    command: `${NODE_BIN} ${KANBAN_GATE_PATH}`,
    async: false,
  },
  {
    matcher: "Edit",
    command: `${NODE_BIN} ${KANBAN_GATE_PATH}`,
    async: false,
  },
  // CD-971: review gate — block cardtask_move→review without passing unit tests
  {
    matcher: "mcp__ukar-kanban__cardtask_move",
    command: `${NODE_BIN} ${KANBAN_GATE_PATH}`,
    async: false,
  },
  // CD-1042: ICG gate — block IaC edits (*.tf, cloudbuild*.yaml, *.envrc) unless checklist complete
  {
    matcher: "Write",
    command: `${NODE_BIN} ${ICG_GATE_PATH}`,
    async: false,
  },
  {
    matcher: "Edit",
    command: `${NODE_BIN} ${ICG_GATE_PATH}`,
    async: false,
  },

  // A2A auto-receive (CD-763): each tool, heartbeat the roster + drain the inbox;
  // identity = session_id from stdin (no env var). Fail-open.
  {
    matcher: "*",
    command: `${NODE_BIN} ${A2A_RECEIVE_PATH}`,
    async: false,
  },
];

// PostToolUse hooks
const POST_HOOKS_TO_ADD = [
  // Auto-sync domain map + RAG index after git commit
  {
    matcher: "Bash",
    command: `${NODE_BIN} ${DOMAINMAP_SYNC_PATH}`,
    async: true,
  },
  // CD-RUNBOOKFORGE-NATIVE-BASH-CAPTURE: forward native Bash ops to the
  // runbookforge detector (fail-open; the Go endpoint owns normalization,
  // workspace resolution by cwd and the eligibility gate).
  {
    matcher: "Bash",
    command: `${NODE_BIN} ${RUNBOOKFORGE_OBSERVE_PATH}`,
    async: true,
  },
];

// SessionStart hooks — inject UKAR topology + governance + live state as additionalContext
const START_HOOKS_TO_ADD = [
  {
    matcher: "",
    command: `${NODE_BIN} ${SESSION_CONTEXT_PATH}`,
    async: false,
  },
  // A2A SessionStart (CD-763): announce to roster + inject session_id + launch the
  // idle-wake subscriber. Identity = session_id (no env var); no-op if no session_id.
  {
    matcher: "",
    command: `${NODE_BIN} ${A2A_SESSION_PATH}`,
    async: true,
  },
];

// PreCompact hooks — flush durable knowledge and timestamped checkpoint before compaction
const PRE_COMPACT_HOOKS_TO_ADD = [
  {
    matcher: "",
    command: `${NODE_BIN} ${PRECOMPACT_PATH}`,
    async: false,
  },
];

// UserPromptSubmit hooks — fire on every user prompt, before dispatch.
// CD-SKILLTELEMETRY-HOOK-INSTALLER: detects <command-name> in the prompt and
// records a skilltelemetry invocation (fonte A of EP-SKILL-USAGE-FEEDBACK).
// Fail-open (async, never blocks the prompt on a slow/unreachable ukar-core).
const USER_PROMPT_SUBMIT_HOOKS_TO_ADD = [
  {
    matcher: "",
    command: `${NODE_BIN} ${SKILL_TELEMETRY_PATH}`,
    async: true,
  },
];

// SessionEnd hooks — deregister from the A2A roster + reap the subscribe daemon
// when the SESSION ends. Must NOT be on Stop: Claude Code's Stop hook fires at
// every turn-end, so wiring a2a-stop.js there deregistered idle agents each turn
// and killed their re-announce daemon, making them flap offline (CD-A2A-STOP-SESSIONEND).
const SESSION_END_HOOKS_TO_ADD = [
  {
    matcher: "",
    command: `${NODE_BIN} ${A2A_STOP_PATH}`,
    async: false,
  },
];

// OTel telemetry env — activates Claude Code token-usage ingestion into the
// ukar-core OTLP receiver (CD-673) so token_summary / cost reports populate (CD-732).
// Read at launch; takes effect on the next Claude Code session.
const TELEMETRY_ENV = {
  CLAUDE_CODE_ENABLE_TELEMETRY: "1",
  OTEL_LOGS_EXPORTER: "otlp",
  // Metrics signal carries the canonical token counter (claude_code.token.usage);
  // without this exporter nothing reaches the /v1/metrics receiver (CD-734) and
  // token_summary stays empty. delta temporality makes each export an increment
  // so cumulative counters are not double-counted (CD-774). Mirrors ukar-claude.sh.
  OTEL_METRICS_EXPORTER: "otlp",
  OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE: "delta",
  OTEL_METRIC_EXPORT_INTERVAL: "10000",
  OTEL_EXPORTER_OTLP_PROTOCOL: "http/json",
  OTEL_EXPORTER_OTLP_ENDPOINT: "http://127.0.0.1:6583",
};

// ── Settings I/O ──────────────────────────────────────────────────────────────

function readSettings(path) {
  try {
    return JSON.parse(readFileSync(path, "utf8"));
  } catch {
    return {};
  }
}

function writeSettings(path, data) {
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(path, JSON.stringify(data, null, 2) + "\n", "utf8");
}

// ── Add logic ─────────────────────────────────────────────────────────────────

function addEntries(settings) {
  const changes = [];

  // MCP servers
  settings.mcpServers ??= {};
  for (const [name, def] of Object.entries(MCP_SERVERS)) {
    if (!settings.mcpServers[name]) {
      settings.mcpServers[name] = def;
      changes.push(`+ mcpServers.${name}`);
    }
  }

  // PreToolUse hooks
  settings.hooks ??= {};
  settings.hooks.PreToolUse ??= [];

  for (const hookDef of HOOKS_TO_ADD) {
    const want = hookScript(hookDef.command);
    const exists = settings.hooks.PreToolUse.some(
      (entry) => entry.matcher === hookDef.matcher &&
        entry.hooks?.some((h) => hookScript(h.command) === want),
    );
    if (!exists) {
      const hook = { type: "command", command: hookDef.command };
      if (hookDef.statusMessage) hook.statusMessage = hookDef.statusMessage;
      if (hookDef.async !== undefined) hook.async = hookDef.async;
      settings.hooks.PreToolUse.push({ matcher: hookDef.matcher, hooks: [hook] });
      changes.push(`+ hooks.PreToolUse[${hookDef.matcher}]`);
    }
  }

  // PostToolUse hooks
  settings.hooks.PostToolUse ??= [];

  for (const hookDef of POST_HOOKS_TO_ADD) {
    const want = hookScript(hookDef.command);
    const exists = settings.hooks.PostToolUse.some(
      (entry) => entry.matcher === hookDef.matcher &&
        entry.hooks?.some((h) => hookScript(h.command) === want),
    );
    if (!exists) {
      const hook = { type: "command", command: hookDef.command };
      if (hookDef.async !== undefined) hook.async = hookDef.async;
      settings.hooks.PostToolUse.push({ matcher: hookDef.matcher, hooks: [hook] });
      changes.push(`+ hooks.PostToolUse[${hookDef.matcher}]`);
    }
  }

  // SessionStart hooks
  settings.hooks.SessionStart ??= [];

  for (const hookDef of START_HOOKS_TO_ADD) {
    const want = hookScript(hookDef.command);
    const exists = settings.hooks.SessionStart.some(
      (entry) => entry.matcher === hookDef.matcher &&
        entry.hooks?.some((h) => hookScript(h.command) === want),
    );
    if (!exists) {
      const hook = { type: "command", command: hookDef.command };
      if (hookDef.async !== undefined) hook.async = hookDef.async;
      settings.hooks.SessionStart.push({ matcher: hookDef.matcher, hooks: [hook] });
      changes.push(`+ hooks.SessionStart[${hookDef.matcher || "*"}]`);
    }
  }

  // PreCompact hooks — deterministic durable-knowledge flush before compaction
  settings.hooks.PreCompact ??= [];

  for (const hookDef of PRE_COMPACT_HOOKS_TO_ADD) {
    const want = hookScript(hookDef.command);
    const exists = settings.hooks.PreCompact.some(
      (entry) => entry.matcher === hookDef.matcher &&
        entry.hooks?.some((h) => hookScript(h.command) === want),
    );
    if (!exists) {
      const hook = { type: "command", command: hookDef.command };
      if (hookDef.async !== undefined) hook.async = hookDef.async;
      settings.hooks.PreCompact.push({ matcher: hookDef.matcher, hooks: [hook] });
      changes.push(`+ hooks.PreCompact[${hookDef.matcher || "*"}]`);
    }
  }

  // UserPromptSubmit hooks
  settings.hooks.UserPromptSubmit ??= [];

  for (const hookDef of USER_PROMPT_SUBMIT_HOOKS_TO_ADD) {
    const want = hookScript(hookDef.command);
    const exists = settings.hooks.UserPromptSubmit.some(
      (entry) => entry.matcher === hookDef.matcher &&
        entry.hooks?.some((h) => hookScript(h.command) === want),
    );
    if (!exists) {
      const hook = { type: "command", command: hookDef.command };
      if (hookDef.async !== undefined) hook.async = hookDef.async;
      settings.hooks.UserPromptSubmit.push({ matcher: hookDef.matcher, hooks: [hook] });
      changes.push(`+ hooks.UserPromptSubmit[${hookDef.matcher || "*"}]`);
    }
  }

  // SessionEnd hooks — deregister this session from the A2A roster when the session
  // actually ends (CD-A2A-STOP-SESSIONEND). NOT Stop, which fires at every turn-end.
  settings.hooks.SessionEnd ??= [];
  for (const hookDef of SESSION_END_HOOKS_TO_ADD) {
    const want = hookScript(hookDef.command);
    const exists = settings.hooks.SessionEnd.some(
      (entry) => entry.matcher === hookDef.matcher &&
        entry.hooks?.some((h) => hookScript(h.command) === want),
    );
    if (!exists) {
      const hook = { type: "command", command: hookDef.command };
      if (hookDef.async !== undefined) hook.async = hookDef.async;
      settings.hooks.SessionEnd.push({ matcher: hookDef.matcher, hooks: [hook] });
      changes.push(`+ hooks.SessionEnd[${hookDef.matcher || "*"}]`);
    }
  }
  // Migration (CD-A2A-STOP-SESSIONEND): a2a-stop.js used to be wired to Stop, which
  // fires every turn-end. Strip that stale entry so a re-run fixes existing installs.
  if (settings.hooks.Stop) {
    const seScripts = new Set(SESSION_END_HOOKS_TO_ADD.map((h) => hookScript(h.command)));
    const before = settings.hooks.Stop.length;
    settings.hooks.Stop = settings.hooks.Stop.filter(
      (entry) => !entry.hooks?.every((h) => seScripts.has(hookScript(h.command))),
    );
    if (settings.hooks.Stop.length !== before) changes.push(`- hooks.Stop[a2a-stop] (migrated → SessionEnd)`);
    if (settings.hooks.Stop.length === 0) delete settings.hooks.Stop;
  }

  // OTel telemetry env (CD-732) — enables Claude Code token-usage ingestion
  // into the ukar-core OTLP receiver (CD-673) so cost reports populate.
  settings.env ??= {};
  for (const [k, v] of Object.entries(TELEMETRY_ENV)) {
    if (settings.env[k] === undefined) {
      settings.env[k] = v;
      changes.push(`+ env.${k}`);
    }
  }

  return changes;
}

// ── Remove logic ──────────────────────────────────────────────────────────────

function removeEntries(settings) {
  const changes = [];

  // MCP servers
  if (settings.mcpServers) {
    for (const name of Object.keys(MCP_SERVERS)) {
      if (name in settings.mcpServers) {
        delete settings.mcpServers[name];
        changes.push(`- mcpServers.${name}`);
      }
    }
  }

  // Hooks added by this script (CD-755: match by stable script path, not the
  // full command — the NODE_BIN prefix varies by env (homebrew vs fnm)).
  const preScripts = new Set(HOOKS_TO_ADD.map((h) => hookScript(h.command)));
  if (settings.hooks?.PreToolUse) {
    settings.hooks.PreToolUse = settings.hooks.PreToolUse.filter((entry) => {
      const keep = !entry.hooks?.every((h) => preScripts.has(hookScript(h.command)));
      if (!keep) changes.push(`- hooks.PreToolUse[${entry.matcher}]`);
      return keep;
    });
  }

  const postScripts = new Set(POST_HOOKS_TO_ADD.map((h) => hookScript(h.command)));
  if (settings.hooks?.PostToolUse) {
    settings.hooks.PostToolUse = settings.hooks.PostToolUse.filter((entry) => {
      const keep = !entry.hooks?.every((h) => postScripts.has(hookScript(h.command)));
      if (!keep) changes.push(`- hooks.PostToolUse[${entry.matcher}]`);
      return keep;
    });
  }

  const startScripts = new Set(START_HOOKS_TO_ADD.map((h) => hookScript(h.command)));
  if (settings.hooks?.SessionStart) {
    settings.hooks.SessionStart = settings.hooks.SessionStart.filter((entry) => {
      const keep = !entry.hooks?.every((h) => startScripts.has(hookScript(h.command)));
      if (!keep) changes.push(`- hooks.SessionStart[${entry.matcher || "*"}]`);
      return keep;
    });
  }

  const preCompactScripts = new Set(PRE_COMPACT_HOOKS_TO_ADD.map((h) => hookScript(h.command)));
  if (settings.hooks?.PreCompact) {
    settings.hooks.PreCompact = settings.hooks.PreCompact.filter((entry) => {
      const keep = !entry.hooks?.every((h) => preCompactScripts.has(hookScript(h.command)));
      if (!keep) changes.push(`- hooks.PreCompact[${entry.matcher || "*"}]`);
      return keep;
    });
    if (settings.hooks.PreCompact.length === 0) delete settings.hooks.PreCompact;
  }

  const userPromptScripts = new Set(USER_PROMPT_SUBMIT_HOOKS_TO_ADD.map((h) => hookScript(h.command)));
  if (settings.hooks?.UserPromptSubmit) {
    settings.hooks.UserPromptSubmit = settings.hooks.UserPromptSubmit.filter((entry) => {
      const keep = !entry.hooks?.every((h) => userPromptScripts.has(hookScript(h.command)));
      if (!keep) changes.push(`- hooks.UserPromptSubmit[${entry.matcher || "*"}]`);
      return keep;
    });
    if (settings.hooks.UserPromptSubmit.length === 0) delete settings.hooks.UserPromptSubmit;
  }

  // a2a-stop.js lives on SessionEnd (CD-A2A-STOP-SESSIONEND); also sweep the legacy
  // Stop location for installs registered before the migration.
  const seScripts = new Set(SESSION_END_HOOKS_TO_ADD.map((h) => hookScript(h.command)));
  for (const key of ["SessionEnd", "Stop"]) {
    if (settings.hooks?.[key]) {
      settings.hooks[key] = settings.hooks[key].filter((entry) => {
        const keep = !entry.hooks?.every((h) => seScripts.has(hookScript(h.command)));
        if (!keep) changes.push(`- hooks.${key}[${entry.matcher || "*"}]`);
        return keep;
      });
      if (settings.hooks[key].length === 0) delete settings.hooks[key];
    }
  }

  // OTel telemetry env added by this script (CD-732)
  if (settings.env) {
    for (const k of Object.keys(TELEMETRY_ENV)) {
      if (k in settings.env) {
        delete settings.env[k];
        changes.push(`- env.${k}`);
      }
    }
    if (Object.keys(settings.env).length === 0) delete settings.env;
  }

  if (changes.length === 0) changes.push("(no UKAR hook entries found to remove)");

  return changes;
}

// ── Main ──────────────────────────────────────────────────────────────────────

const settings = readSettings(settingsPath);
const changes = REMOVE ? removeEntries(settings) : addEntries(settings);

if (changes.length === 0) {
  console.log(`No changes needed — settings already up to date (${settingsPath})`);
  process.exit(0);
}

console.log(`Target: ${settingsPath}`);
console.log(changes.map((c) => `  ${c}`).join("\n"));

if (DRY_RUN) {
  console.log("\n[dry-run] No files written.");
} else {
  writeSettings(settingsPath, settings);
  console.log("\nDone.");
}
