#!/usr/bin/env node
/**
 * UKAR OpenCode Register — install UKAR MCP servers in opencode.json.
 *
 * Usage:
 *   node scripts/register-opencode.js [--global] [--workspace] [--dry-run] [--remove]
 *   node scripts/register-opencode.js [--core-url=http://127.0.0.1:6583] [--workspace-id=<id>]
 *
 * Flags:
 *   --global             target ~/.config/opencode/opencode.json (default)
 *   --workspace          target <project>/opencode.json
 *   --dry-run            print changes without writing
 *   --remove             remove UKAR OpenCode MCP entries instead of adding
 *   --core-url=<url>     UKAR core URL to add when absent (default http://127.0.0.1:6583)
 *   --workspace-id=<id>  optional UKAR_WORKSPACE_ID to add when absent
 *
 * Idempotent: safe to run multiple times. Existing user environment values on
 * UKAR MCP entries are preserved.
 */

import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { homedir } from "node:os";
import { fileURLToPath } from "node:url";

const __dir = dirname(fileURLToPath(import.meta.url));
const PROJECT_ROOT = resolve(__dir, "..");
const NODE_BIN = process.execPath;

const args = process.argv.slice(2);
const DRY_RUN = args.includes("--dry-run");
const REMOVE = args.includes("--remove");
const WORKSPACE = args.includes("--workspace");
const GLOBAL = args.includes("--global");

if (WORKSPACE && GLOBAL) {
  process.stderr.write("Use only one target: --global or --workspace\n");
  process.exit(1);
}

function argValue(name, fallback) {
  const prefix = `${name}=`;
  const found = args.find((arg) => arg.startsWith(prefix));
  return found ? found.slice(prefix.length) : fallback;
}

const CORE_URL = argValue("--core-url", "http://127.0.0.1:6583");
const WORKSPACE_ID = argValue("--workspace-id", "");

const configPath = WORKSPACE
  ? resolve(PROJECT_ROOT, "opencode.json")
  : resolve(process.env.XDG_CONFIG_HOME || resolve(homedir(), ".config"), "opencode", "opencode.json");

const MCP_SERVERS = {
  "ukar-kanban": "index-kanban.js",
  "ukar-code": "index-code.js",
  "ukar-workspace": "index-workspace.js",
  "ukar-system": "index-system.js",
  "ukar-data": "index-data.js",
  "ukar-infra": "index-infra.js",
  "ukar-security": "index-security.js",
};

function stripJsonComments(input) {
  let out = "";
  let inString = false;
  let quote = "";
  let escaped = false;

  for (let i = 0; i < input.length; i += 1) {
    const ch = input[i];
    const next = input[i + 1];

    if (inString) {
      out += ch;
      if (escaped) {
        escaped = false;
      } else if (ch === "\\") {
        escaped = true;
      } else if (ch === quote) {
        inString = false;
        quote = "";
      }
      continue;
    }

    if (ch === '"' || ch === "'") {
      inString = true;
      quote = ch;
      out += ch;
      continue;
    }

    if (ch === "/" && next === "/") {
      while (i < input.length && input[i] !== "\n") i += 1;
      out += "\n";
      continue;
    }

    if (ch === "/" && next === "*") {
      i += 2;
      while (i < input.length && !(input[i] === "*" && input[i + 1] === "/")) {
        if (input[i] === "\n") out += "\n";
        i += 1;
      }
      i += 1;
      continue;
    }

    out += ch;
  }

  return out;
}

function removeTrailingCommas(input) {
  let out = "";
  let inString = false;
  let quote = "";
  let escaped = false;

  for (let i = 0; i < input.length; i += 1) {
    const ch = input[i];

    if (inString) {
      out += ch;
      if (escaped) {
        escaped = false;
      } else if (ch === "\\") {
        escaped = true;
      } else if (ch === quote) {
        inString = false;
        quote = "";
      }
      continue;
    }

    if (ch === '"' || ch === "'") {
      inString = true;
      quote = ch;
      out += ch;
      continue;
    }

    if (ch === ",") {
      let j = i + 1;
      while (j < input.length && /\s/.test(input[j])) j += 1;
      if (input[j] === "}" || input[j] === "]") continue;
    }

    out += ch;
  }

  return out;
}

function parseConfig(raw, path) {
  try {
    return JSON.parse(raw);
  } catch {
    try {
      return JSON.parse(removeTrailingCommas(stripJsonComments(raw)));
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      throw new Error(`Could not parse ${path} as JSON/JSONC: ${msg}`);
    }
  }
}

function readConfig(path) {
  if (!existsSync(path)) return {};
  const raw = readFileSync(path, "utf8");
  if (raw.trim().length === 0) return {};
  return parseConfig(raw, path);
}

function writeConfig(path, data) {
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(path, `${JSON.stringify(data, null, 2)}\n`, "utf8");
}

function desiredServer(entrypoint) {
  const environment = { UKAR_CORE_URL: CORE_URL };
  if (WORKSPACE_ID) environment.UKAR_WORKSPACE_ID = WORKSPACE_ID;

  const server = {
    type: "local",
    command: [NODE_BIN, resolve(PROJECT_ROOT, "ukar-mcp", "dist", entrypoint)],
    environment,
    enabled: true,
  };

  if (WORKSPACE) server.cwd = PROJECT_ROOT;
  return server;
}

function sameJson(a, b) {
  return JSON.stringify(a) === JSON.stringify(b);
}

function mergeServer(existing, desired) {
  const current = existing && typeof existing === "object" && !Array.isArray(existing) ? existing : {};
  const currentEnv =
    current.environment && typeof current.environment === "object" && !Array.isArray(current.environment)
      ? current.environment
      : {};

  return {
    ...current,
    type: current.type ?? desired.type,
    command: current.command ?? desired.command,
    environment: { ...desired.environment, ...currentEnv },
    enabled: current.enabled ?? desired.enabled,
    ...(desired.cwd && current.cwd === undefined ? { cwd: desired.cwd } : {}),
  };
}

function addEntries(config) {
  const changes = [];
  const next = { ...config };
  next.$schema ??= "https://opencode.ai/config.json";
  next.mcp = next.mcp && typeof next.mcp === "object" && !Array.isArray(next.mcp) ? { ...next.mcp } : {};

  for (const [name, entrypoint] of Object.entries(MCP_SERVERS)) {
    const desired = desiredServer(entrypoint);
    const existing = next.mcp[name];
    const merged = mergeServer(existing, desired);

    if (existing === undefined) {
      next.mcp[name] = merged;
      changes.push(`+ mcp.${name}`);
      continue;
    }

    if (!sameJson(existing, merged)) {
      next.mcp[name] = merged;
      changes.push(`~ mcp.${name}`);
    }
  }

  return { next, changes };
}

function removeEntries(config) {
  const changes = [];
  const next = { ...config };
  if (!next.mcp || typeof next.mcp !== "object" || Array.isArray(next.mcp)) {
    return { next, changes: ["(no UKAR OpenCode MCP entries found to remove)"] };
  }

  next.mcp = { ...next.mcp };
  for (const name of Object.keys(MCP_SERVERS)) {
    if (name in next.mcp) {
      delete next.mcp[name];
      changes.push(`- mcp.${name}`);
    }
  }

  if (Object.keys(next.mcp).length === 0) delete next.mcp;
  if (changes.length === 0) changes.push("(no UKAR OpenCode MCP entries found to remove)");
  return { next, changes };
}

let config;
try {
  config = readConfig(configPath);
} catch (err) {
  const msg = err instanceof Error ? err.message : String(err);
  process.stderr.write(`${msg}\n`);
  process.exit(1);
}

const { next, changes } = REMOVE ? removeEntries(config) : addEntries(config);
const changed = !sameJson(config, next);

if (!changed) {
  console.log(`No changes needed — OpenCode config already up to date (${configPath})`);
  if (changes.length > 0) console.log(changes.map((c) => `  ${c}`).join("\n"));
  process.exit(0);
}

console.log(`Target: ${configPath}`);
console.log(changes.map((c) => `  ${c}`).join("\n"));

if (DRY_RUN) {
  console.log("\n[dry-run] No files written.");
} else {
  writeConfig(configPath, next);
  console.log("\nDone.");
}
