#!/usr/bin/env node
/**
 * register — registers UKAR MCP servers and governance hooks in Claude Code settings.
 *
 * Writes to ~/.claude/settings.json (global, applies to all Claude Code workspaces)
 * or .claude/settings.json in the current directory (--workspace mode).
 *
 * Usage:
 *   node scripts/register.js              # global (default)
 *   node scripts/register.js --workspace  # project-local
 *   node scripts/register.js --dry-run    # preview without writing
 *   node scripts/register.js --remove     # remove UKAR entries
 *
 * Idempotent: re-running updates paths without duplicating entries.
 * Non-UKAR entries in settings.json are never touched.
 */

import { readFileSync, writeFileSync, existsSync, mkdirSync } from "node:fs";
import { join, dirname, resolve } from "node:path";
import { homedir } from "node:os";
import { fileURLToPath } from "node:url";

const __dirname = fileURLToPath(new URL(".", import.meta.url));
const DIST_DIR = resolve(__dirname, "../dist");
const HOOKS_DIR = resolve(__dirname, "hooks");

// ── Flags ─────────────────────────────────────────────────────────────────────

const argv = process.argv.slice(2);
const workspaceMode = argv.includes("--workspace");
const dryRun = argv.includes("--dry-run");
const remove = argv.includes("--remove");

// ── MCP server entries ────────────────────────────────────────────────────────

const NODE_BIN = process.execPath;

const UKAR_SERVERS = {
  "ukar-kanban": join(DIST_DIR, "index-kanban.js"),
  "ukar-code":   join(DIST_DIR, "index-code.js"),
  "ukar-infra":  join(DIST_DIR, "index-infra.js"),
  "ukar-data":   join(DIST_DIR, "index-data.js"),
};

// ── Hook entries ──────────────────────────────────────────────────────────────

const GUARDRAILS_PATH = join(HOOKS_DIR, "guardrails.js");
const GATE_CHECK_PATH = join(HOOKS_DIR, "kanban-gate-check.js");

function buildHooks() {
  return {
    PreToolUse: [
      {
        matcher: "",
        hooks: [{ type: "command", command: `node ${GUARDRAILS_PATH}` }],
      },
      {
        matcher: "mcp__ukar-kanban__kanban_card-move",
        hooks: [{ type: "command", command: `node ${GATE_CHECK_PATH}` }],
      },
    ],
  };
}

// ── Settings path ─────────────────────────────────────────────────────────────

const settingsPath = workspaceMode
  ? join(process.cwd(), ".claude", "settings.json")
  : join(homedir(), ".claude", "settings.json");

const scope = workspaceMode ? "workspace" : "global";
console.log(`\x1b[2mSettings: ${settingsPath} (${scope})\x1b[0m`);

// ── Read existing settings ────────────────────────────────────────────────────

let settings = {};
if (existsSync(settingsPath)) {
  try {
    settings = JSON.parse(readFileSync(settingsPath, "utf-8"));
  } catch {
    console.error(`\x1b[31m✗ Failed to parse ${settingsPath}\x1b[0m`);
    process.exit(1);
  }
}

// ── Remove mode ───────────────────────────────────────────────────────────────

if (remove) {
  let changed = false;
  if (settings.mcpServers) {
    for (const name of Object.keys(UKAR_SERVERS)) {
      if (settings.mcpServers[name]) {
        delete settings.mcpServers[name];
        changed = true;
        console.log(`\x1b[32m✓ Removed ${name}\x1b[0m`);
      }
    }
    if (Object.keys(settings.mcpServers).length === 0) delete settings.mcpServers;
  }
  // Remove UKAR hook entries
  if (settings.hooks?.PreToolUse) {
    const before = settings.hooks.PreToolUse.length;
    settings.hooks.PreToolUse = settings.hooks.PreToolUse.filter(
      (h) => !h.hooks?.some(
        (e) => e.command?.includes("guardrails.js") || e.command?.includes("kanban-gate-check.js")
      )
    );
    if (settings.hooks.PreToolUse.length !== before) {
      changed = true;
      console.log(`\x1b[32m✓ Removed UKAR hooks\x1b[0m`);
    }
    if (settings.hooks.PreToolUse.length === 0) delete settings.hooks.PreToolUse;
    if (Object.keys(settings.hooks).length === 0) delete settings.hooks;
  }
  if (!changed) {
    console.log(`\x1b[33m⚠ No UKAR entries found — nothing to remove\x1b[0m`);
    process.exit(0);
  }
  if (!dryRun) {
    writeSettings(settingsPath, settings);
  } else {
    console.log(`\n\x1b[2m[dry-run] Would write:\x1b[0m`);
    console.log(JSON.stringify(settings, null, 2));
  }
  process.exit(0);
}

// ── Register mode ─────────────────────────────────────────────────────────────

if (!remove) {
  // Validate dist exists
  const missingDist = Object.entries(UKAR_SERVERS).filter(([, p]) => !existsSync(p));
  if (missingDist.length > 0) {
    console.error(`\x1b[31m✗ dist/ not found — run npm run build first:\x1b[0m`);
    for (const [name, p] of missingDist) console.error(`  ${name}: ${p}`);
    process.exit(1);
  }

  if (!settings.mcpServers) settings.mcpServers = {};

  // Register each MCP server
  for (const [name, serverPath] of Object.entries(UKAR_SERVERS)) {
    const existing = settings.mcpServers[name];
    settings.mcpServers[name] = { command: NODE_BIN, args: [serverPath], env: {} };
    if (existing?.args?.[0] === serverPath) {
      console.log(`\x1b[2m~ ${name} already registered (no change)\x1b[0m`);
    } else if (existing) {
      console.log(`\x1b[33m~ Updated ${name}\x1b[0m`);
    } else {
      console.log(`\x1b[32m✓ Registered ${name}\x1b[0m`);
    }
  }

  // Merge hooks (idempotent by command string)
  if (!settings.hooks) settings.hooks = {};
  if (!settings.hooks.PreToolUse) settings.hooks.PreToolUse = [];

  const newHooks = buildHooks();
  for (const entry of newHooks.PreToolUse) {
    const cmd = entry.hooks[0].command;
    const exists = settings.hooks.PreToolUse.some(
      (h) => h.hooks?.some((e) => e.command === cmd)
    );
    if (!exists) {
      settings.hooks.PreToolUse.push(entry);
      console.log(`\x1b[32m✓ Hook registered: ${cmd}\x1b[0m`);
    } else {
      console.log(`\x1b[2m~ Hook already registered (no change): ${cmd}\x1b[0m`);
    }
  }
}

// ── Write ─────────────────────────────────────────────────────────────────────

if (dryRun) {
  console.log(`\n\x1b[2m[dry-run] Would write:\x1b[0m`);
  console.log(JSON.stringify(settings, null, 2));
  process.exit(0);
}

writeSettings(settingsPath, settings);
console.log(`\n\x1b[33m→ Restart Claude Code to apply changes.\x1b[0m`);

// ── Helpers ───────────────────────────────────────────────────────────────────

function writeSettings(path, data) {
  const dir = dirname(path);
  if (!existsSync(dir)) mkdirSync(dir, { recursive: true });
  writeFileSync(path, JSON.stringify(data, null, 2) + "\n", "utf-8");
  console.log(`\x1b[32m✓ Written: ${path}\x1b[0m`);
}
