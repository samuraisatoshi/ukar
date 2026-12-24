#!/usr/bin/env node
// register-all.js — Idempotent multi-harness MCP registrar (CD-ONTO-24, CD-SWARM-11, CD-HOS-05).
// Supports: claude, codex, antigravity, opencode, cursor, grok, all.
// Profiles: split (7 focused ukar-* servers) | core (single ukar-core-lean server).
// Optional zero-key local provider routing: --local-provider none|magnitude|ollama.
//
// CRITICAL INVARIANT: Never writes UKAR_WORKSPACE_ID globally into any harness
// config so multi-workspace machines resolve workspaces dynamically.

import { chmodSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import {
  buildGrokPersona,
  buildGrokPreToolHook,
  buildLocalProviderProfile,
  buildThinFrontDoorSkill,
} from "./lib/harness-templates.js";

const SCRIPT_DIR = dirname(fileURLToPath(import.meta.url));
const DEFAULT_ROOT = resolve(SCRIPT_DIR, "..");

export const SPLIT_SERVERS = [
  "ukar-code",
  "ukar-data",
  "ukar-infra",
  "ukar-kanban",
  "ukar-workspace",
  "ukar-system",
  "ukar-security",
];

export const ALL_HARNESSES = ["claude", "codex", "antigravity", "opencode", "cursor", "grok"];

/** Build stdio MCP server map for the given profile without UKAR_WORKSPACE_ID. */
export function buildServerEntries(root, profile = "split", baseUrl = "http://127.0.0.1:6583") {
  const names = profile === "core" ? ["ukar-core-lean"] : SPLIT_SERVERS;
  const entries = {};
  for (const name of names) {
    entries[name] = {
      command: "node",
      args: [join(root, "mcp", `${name}.js`)],
      env: {
        UKAR_CORE_URL: baseUrl,
      },
    };
  }
  return entries;
}

function readJsonOrDefault(filePath, fallback) {
  if (!existsSync(filePath)) return structuredClone(fallback);
  return JSON.parse(readFileSync(filePath, "utf8"));
}

function writeJson(filePath, data, dryRun) {
  if (dryRun) return;
  mkdirSync(dirname(filePath), { recursive: true });
  writeFileSync(filePath, `${JSON.stringify(data, null, 2)}\n`, "utf8");
}

function writeText(filePath, content, dryRun, mode) {
  if (dryRun) return;
  mkdirSync(dirname(filePath), { recursive: true });
  writeFileSync(filePath, content, "utf8");
  if (mode) chmodSync(filePath, mode);
}

function mergeServers(existing, incoming) {
  const next = { ...(existing ?? {}) };
  for (const [k, v] of Object.entries(incoming)) {
    next[k] = v;
  }
  return next;
}

const HTTP_PROFILE_MAP = {
  "ukar-core-lean": "core",
  "ukar-code": "code",
  "ukar-data": "data",
  "ukar-infra": "infra",
  "ukar-kanban": "kanban",
  "ukar-workspace": "workspace",
  "ukar-system": "system",
  "ukar-security": "security",
};

/** Build Streamable HTTP MCP server map for the given profile without UKAR_WORKSPACE_ID. */
export function buildHttpServerEntries(profile = "split", baseUrl = "http://127.0.0.1:6583", apiKey = "") {
  const cleanBase = baseUrl.replace(/\/+$/, "");
  const names = profile === "core" ? ["ukar-core-lean"] : SPLIT_SERVERS;
  const headers = apiKey ? { Authorization: `Bearer ${apiKey}` } : null;
  const entries = {};
  for (const name of names) {
    const slug = HTTP_PROFILE_MAP[name];
    entries[name] = {
      type: "http",
      url: `${cleanBase}/mcp/${slug}`,
      ...(headers ? { headers: { ...headers } } : {}),
    };
  }
  return entries;
}

export function buildParabokEntry(mode = "stdio", { command = "parabok", url = "http://127.0.0.1:6589/mcp" } = {}) {
  const norm = String(mode || "none").toLowerCase();
  if (norm === "none" || norm === "false" || norm === "") return null;
  if (norm === "http") {
    return { type: "http", url };
  }
  if (norm === "stdio" || norm === "true") {
    return { command, args: ["mcp"] };
  }
  throw new Error(`Unsupported --with-parabok mode: ${mode} (expected none, stdio, or http)`);
}

export function toOpenCodeEntries(entries, transport = "stdio") {
  const out = {};
  for (const [name, spec] of Object.entries(entries)) {
    const isHttp = spec.type === "http" || (transport === "http" && typeof spec.url === "string");
    if (isHttp) {
      out[name] = {
        type: "remote",
        url: spec.url,
        ...(spec.headers ? { headers: { ...spec.headers } } : {}),
        enabled: true,
      };
    } else {
      out[name] = {
        type: "local",
        command: [spec.command, ...(spec.args ?? [])],
        ...(spec.env && Object.keys(spec.env).length > 0 ? { environment: { ...spec.env } } : {}),
        enabled: true,
      };
    }
  }
  return out;
}

export function toAntigravityEntries(entries, transport = "stdio") {
  const out = {};
  for (const [name, spec] of Object.entries(entries)) {
    const isHttp = spec.type === "http" || (transport === "http" && typeof spec.url === "string");
    if (!isHttp) {
      out[name] = spec;
      continue;
    }
    const url = name.startsWith("ukar-")
      ? `${spec.url}${spec.url.includes("?") ? "&" : "?"}tool_style=underscore`
      : spec.url;
    out[name] = {
      serverUrl: url,
      ...(spec.headers ? { headers: { ...spec.headers } } : {}),
    };
  }
  return out;
}

export function toCodexTomlBlock(entries, transport = "stdio") {
  const lines = ["# BEGIN UKAR-MCP MANAGED"];
  for (const [name, spec] of Object.entries(entries)) {
    const isHttp = spec.type === "http" || (transport === "http" && typeof spec.url === "string");
    lines.push(`[mcp_servers."${name}"]`);
    if (isHttp) {
      lines.push(`url = ${JSON.stringify(spec.url)}`);
      if (spec.headers && Object.keys(spec.headers).length > 0) {
        lines.push(`[mcp_servers."${name}".http_headers]`);
        for (const [hk, hv] of Object.entries(spec.headers)) {
          lines.push(`${hk} = ${JSON.stringify(hv)}`);
        }
      }
    } else {
      lines.push(`command = ${JSON.stringify(spec.command)}`);
      lines.push(`args = ${JSON.stringify(spec.args ?? [])}`);
      if (spec.env && Object.keys(spec.env).length > 0) {
        lines.push(`[mcp_servers."${name}".env]`);
        for (const [ek, ev] of Object.entries(spec.env)) {
          lines.push(`${ek} = ${JSON.stringify(ev)}`);
        }
      }
    }
    lines.push("");
  }
  lines.push("# END UKAR-MCP MANAGED");
  return lines.join("\n");
}

function skillDirFor(home, target) {
  switch (target) {
    case "claude":
      return join(home, ".claude", "skills");
    case "codex":
      return join(home, ".codex", "skills");
    case "antigravity":
      return join(home, ".gemini", "antigravity", "skills");
    case "opencode":
      return join(home, ".config", "opencode", "skills");
    case "cursor":
      return join(home, ".cursor", "skills");
    case "grok":
      return join(home, ".grok", "skills");
    default:
      return null;
  }
}

function emitThinSkill(home, target, dryRun) {
  const base = skillDirFor(home, target);
  if (!base) return null;
  const legacyFile = join(base, "ukar-frontdoor.md");
  if (!dryRun && existsSync(legacyFile)) {
    rmSync(legacyFile, { force: true });
  }
  const dest = join(base, "ukar-frontdoor", "SKILL.md");
  writeText(dest, buildThinFrontDoorSkill(), dryRun);
  return dest;
}

/** Register UKAR MCP entries, optional local zero-key profiles, and thin skills idempotently. */
export function registerAll({
  harness = "all",
  profile = "split",
  transport = "stdio",
  apiKey = "",
  root = DEFAULT_ROOT,
  home = homedir(),
  baseUrl = "http://127.0.0.1:6583",
  localProvider = "none",
  localModel = "",
  withParabok = "none",
  parabokCommand = "parabok",
  parabokUrl = "http://127.0.0.1:6589/mcp",
  emitSkills = true,
  dryRun = false,
} = {}) {
  const normTransport = String(transport || "stdio").toLowerCase();
  if (!["stdio", "http"].includes(normTransport)) {
    throw new Error(`Unsupported transport: ${transport} (expected stdio or http)`);
  }
  const normProvider = String(localProvider || "none").toLowerCase();
  if (!["none", "magnitude", "ollama"].includes(normProvider)) {
    throw new Error(`Unsupported local provider: ${localProvider}`);
  }
  const targets = harness === "all" ? ALL_HARNESSES : [harness];
  const entries =
    normTransport === "http"
      ? buildHttpServerEntries(profile, baseUrl, apiKey)
      : buildServerEntries(root, profile, baseUrl);
  const parabokEntry = buildParabokEntry(withParabok, { command: parabokCommand, url: parabokUrl });
  if (parabokEntry) {
    entries.parabok = parabokEntry;
  }
  const updated = [];

  for (const target of targets) {
    const extras = [];
    if (target === "claude") {
      const p = join(home, ".claude.json");
      const doc = readJsonOrDefault(p, {});
      doc.mcpServers = mergeServers(doc.mcpServers, entries);
      writeJson(p, doc, dryRun);

      const lp = buildLocalProviderProfile("claude", normProvider, { localModel });
      if (lp) {
        const localProfilePath = join(home, ".claude", "ukar-local-profile.json");
        writeJson(localProfilePath, lp, dryRun);
        extras.push(localProfilePath);

        const settingsPath = join(home, ".claude", "settings.json");
        const settings = readJsonOrDefault(settingsPath, {});
        settings.env = { ...(settings.env ?? {}), ...lp.env };
        writeJson(settingsPath, settings, dryRun);
        extras.push(settingsPath);
      }
      if (emitSkills) extras.push(emitThinSkill(home, target, dryRun));
      updated.push({ harness: target, path: p, servers: Object.keys(entries), extras });
    } else if (target === "antigravity") {
      const p = join(home, ".gemini", "config", "mcp_config.json");
      const doc = readJsonOrDefault(p, {});
      doc.mcpServers = mergeServers(doc.mcpServers, toAntigravityEntries(entries, normTransport));
      writeJson(p, doc, dryRun);
      if (emitSkills) extras.push(emitThinSkill(home, target, dryRun));
      updated.push({ harness: target, path: p, servers: Object.keys(entries), extras });
    } else if (target === "opencode") {
      const p = join(home, ".config", "opencode", "opencode.json");
      const doc = readJsonOrDefault(p, {});
      doc.mcp = mergeServers(doc.mcp, toOpenCodeEntries(entries, normTransport));
      const lp = buildLocalProviderProfile("opencode", normProvider, { localModel });
      if (lp) {
        doc.provider = mergeServers(doc.provider, lp.provider);
      }
      writeJson(p, doc, dryRun);
      if (emitSkills) extras.push(emitThinSkill(home, target, dryRun));
      updated.push({ harness: target, path: p, servers: Object.keys(entries), extras });
    } else if (target === "codex") {
      const p = join(home, ".codex", "config.toml");
      const prev = existsSync(p) ? readFileSync(p, "utf8") : "";
      const block = toCodexTomlBlock(entries, normTransport);
      const re = /# BEGIN UKAR-MCP MANAGED[\s\S]*?# END UKAR-MCP MANAGED/;
      const next = re.test(prev)
        ? prev.replace(re, block)
        : `${prev.trimEnd()}${prev.trim() ? "\n\n" : ""}${block}\n`;
      writeText(p, next, dryRun);
      if (emitSkills) extras.push(emitThinSkill(home, target, dryRun));
      updated.push({ harness: target, path: p, servers: Object.keys(entries), extras });
    } else if (target === "cursor") {
      const p = join(home, ".cursor", "mcp.json");
      const doc = readJsonOrDefault(p, {});
      doc.mcpServers = mergeServers(doc.mcpServers, entries);
      writeJson(p, doc, dryRun);
      if (emitSkills) extras.push(emitThinSkill(home, target, dryRun));
      updated.push({ harness: target, path: p, servers: Object.keys(entries), extras });
    } else if (target === "grok") {
      const p = join(home, ".grok", "mcp.json");
      const doc = readJsonOrDefault(p, {});
      doc.mcpServers = mergeServers(doc.mcpServers, entries);
      writeJson(p, doc, dryRun);

      const personaPath = join(home, ".grok", "agents", "ukar-worker.md");
      writeText(personaPath, buildGrokPersona(), dryRun);
      extras.push(personaPath);

      const hookPath = join(home, ".grok", "hooks", "ukar-card-gate.sh");
      writeText(hookPath, buildGrokPreToolHook(), dryRun, 0o755);
      extras.push(hookPath);

      if (emitSkills) extras.push(emitThinSkill(home, target, dryRun));
      updated.push({ harness: target, path: p, servers: Object.keys(entries), extras });
    } else {
      throw new Error(`Unsupported harness: ${target}`);
    }
  }
  return updated;
}

function parseFlags(argv) {
  const opts = {
    harness: "all",
    profile: "split",
    transport: "stdio",
    apiKey: "",
    baseUrl: "http://127.0.0.1:6583",
    root: DEFAULT_ROOT,
    home: homedir(),
    localProvider: "none",
    localModel: "",
    withParabok: "none",
    parabokCommand: "parabok",
    parabokUrl: "http://127.0.0.1:6589/mcp",
    emitSkills: true,
    dryRun: false,
  };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === "--dry-run") opts.dryRun = true;
    else if (a === "--no-skills") opts.emitSkills = false;
    else if (a === "--with-parabok") {
      const next = argv[i + 1];
      if (next && !next.startsWith("--")) {
        opts.withParabok = argv[++i];
      } else {
        opts.withParabok = "stdio";
      }
    } else if (a.startsWith("--with-parabok=")) {
      opts.withParabok = a.slice("--with-parabok=".length);
    } else if (a === "--parabok-url") opts.parabokUrl = argv[++i];
    else if (a === "--parabok-command") opts.parabokCommand = argv[++i];
    else if (a === "--harness") opts.harness = argv[++i];
    else if (a === "--profile") opts.profile = argv[++i];
    else if (a === "--transport") opts.transport = argv[++i];
    else if (a === "--base-url") opts.baseUrl = argv[++i];
    else if (a === "--api-key") opts.apiKey = argv[++i];
    else if (a === "--root") opts.root = resolve(argv[++i]);
    else if (a === "--home") opts.home = resolve(argv[++i]);
    else if (a === "--local-provider") opts.localProvider = argv[++i];
    else if (a === "--local-model") opts.localModel = argv[++i];
    else throw new Error(`Unknown flag: ${a}`);
  }
  return opts;
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const res = registerAll(parseFlags(process.argv.slice(2)));
  console.log(JSON.stringify(res, null, 2));
}
