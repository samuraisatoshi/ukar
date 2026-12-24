import assert from "node:assert";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { buildHttpServerEntries, buildServerEntries, registerAll } from "./register-all.js";

function tmpHome() {
  return fs.mkdtempSync(path.join(os.tmpdir(), "ukar-register-test-"));
}

function walkFiles(dir) {
  const out = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) out.push(...walkFiles(full));
    else out.push(full);
  }
  return out;
}

let passed = 0;
function test(name, fn) {
  fn();
  passed++;
  process.stdout.write(`ok - ${name}\n`);
}

test("buildServerEntries never injects UKAR_WORKSPACE_ID", () => {
  for (const profile of ["split", "core"]) {
    const entries = buildServerEntries("/repo", profile);
    const json = JSON.stringify(entries);
    assert.ok(!json.includes("UKAR_WORKSPACE_ID"), `global pin found in ${profile}`);
  }
  assert.strictEqual(Object.keys(buildServerEntries("/repo", "split")).length, 7);
  assert.deepStrictEqual(Object.keys(buildServerEntries("/repo", "core")), ["ukar-core-lean"]);
});

test("registerAll covers all 6 harnesses, preserves foreign MCP, and is idempotent", () => {
  const home = tmpHome();
  const root = "/tmp/ukar-repo";

  // Seed unrelated server in all 6 harnesses + legacy duplicate skill file.
  fs.mkdirSync(path.join(home, ".gemini", "config"), { recursive: true });
  fs.writeFileSync(
    path.join(home, ".gemini", "config", "mcp_config.json"),
    JSON.stringify({ mcpServers: { foreign: { command: "echo" } } }),
  );
  fs.writeFileSync(
    path.join(home, ".claude.json"),
    JSON.stringify({ mcpServers: { foreign: { command: "echo" } } }),
  );
  fs.mkdirSync(path.join(home, ".config", "opencode", "skills"), { recursive: true });
  fs.writeFileSync(
    path.join(home, ".config", "opencode", "opencode.json"),
    JSON.stringify({ mcp: { foreign: { type: "local", command: ["echo"] } } }),
  );
  fs.writeFileSync(
    path.join(home, ".config", "opencode", "skills", "ukar-frontdoor.md"),
    "legacy duplicate",
  );
  fs.mkdirSync(path.join(home, ".codex"), { recursive: true });
  fs.writeFileSync(path.join(home, ".codex", "config.toml"), "[mcp_servers.foreign]\ncommand = \"echo\"\n");
  fs.mkdirSync(path.join(home, ".cursor"), { recursive: true });
  fs.writeFileSync(
    path.join(home, ".cursor", "mcp.json"),
    JSON.stringify({ mcpServers: { foreign: { command: "echo" } } }),
  );
  fs.mkdirSync(path.join(home, ".grok"), { recursive: true });
  fs.writeFileSync(
    path.join(home, ".grok", "mcp.json"),
    JSON.stringify({ mcpServers: { foreign: { command: "echo" } } }),
  );

  registerAll({ harness: "all", profile: "split", root, home });
  const snap1 = fs.readFileSync(path.join(home, ".codex", "config.toml"), "utf8");
  const cursorSnap1 = fs.readFileSync(path.join(home, ".cursor", "mcp.json"), "utf8");
  const grokSnap1 = fs.readFileSync(path.join(home, ".grok", "mcp.json"), "utf8");
  registerAll({ harness: "all", profile: "split", root, home });
  const snap2 = fs.readFileSync(path.join(home, ".codex", "config.toml"), "utf8");
  const cursorSnap2 = fs.readFileSync(path.join(home, ".cursor", "mcp.json"), "utf8");
  const grokSnap2 = fs.readFileSync(path.join(home, ".grok", "mcp.json"), "utf8");

  assert.strictEqual(snap1, snap2, "codex config must be idempotent");
  assert.strictEqual(cursorSnap1, cursorSnap2, "cursor config must be idempotent");
  assert.strictEqual(grokSnap1, grokSnap2, "grok config must be idempotent");
  assert.ok(snap2.includes("foreign"), "codex must preserve foreign server");

  for (const rel of [
    ".gemini/config/mcp_config.json",
    ".claude.json",
    ".config/opencode/opencode.json",
    ".cursor/mcp.json",
    ".grok/mcp.json",
  ]) {
    const txt = fs.readFileSync(path.join(home, rel), "utf8");
    assert.ok(txt.includes("foreign"), `${rel} must preserve foreign server`);
  }

  // Grok persona and executable hook emitted.
  const persona = fs.readFileSync(path.join(home, ".grok", "agents", "ukar-worker.md"), "utf8");
  assert.ok(persona.includes("UKAR-MANAGED-PERSONA"));
  const hookPath = path.join(home, ".grok", "hooks", "ukar-card-gate.sh");
  const hookMode = fs.statSync(hookPath).mode & 0o111;
  assert.ok(hookMode !== 0, "grok hook must be executable");

  // Legacy duplicate skill removed; single canonical SKILL.md present.
  assert.ok(!fs.existsSync(path.join(home, ".config", "opencode", "skills", "ukar-frontdoor.md")));
  for (const skillFile of [
    ".claude/skills/ukar-frontdoor/SKILL.md",
    ".codex/skills/ukar-frontdoor/SKILL.md",
    ".gemini/antigravity/skills/ukar-frontdoor/SKILL.md",
    ".config/opencode/skills/ukar-frontdoor/SKILL.md",
    ".cursor/skills/ukar-frontdoor/SKILL.md",
    ".grok/skills/ukar-frontdoor/SKILL.md",
  ]) {
    const content = fs.readFileSync(path.join(home, skillFile), "utf8");
    assert.ok(content.includes("UKAR-MANAGED-FRONTDOOR-SKILL"), `missing marker in ${skillFile}`);
  }

  // ZERO occurrences of UKAR_WORKSPACE_ID across every generated file.
  for (const f of walkFiles(home)) {
    const txt = fs.readFileSync(f, "utf8");
    assert.ok(!txt.includes("UKAR_WORKSPACE_ID"), `global workspace pin leaked in ${f}`);
  }
});

test("zero-key local profiles route OpenCode and Claude Code to Magnitude and Ollama", () => {
  for (const localProvider of ["magnitude", "ollama"]) {
    const home = tmpHome();
    registerAll({ harness: "all", profile: "split", root: "/tmp/ukar-repo", home, localProvider });

    const oc = JSON.parse(fs.readFileSync(path.join(home, ".config", "opencode", "opencode.json"), "utf8"));
    const providerKey = localProvider === "ollama" ? "ukar-local-ollama" : "ukar-local-magnitude";
    assert.ok(oc.provider?.[providerKey]?.options?.baseURL, `missing opencode ${providerKey}`);

    const claudeSettings = JSON.parse(fs.readFileSync(path.join(home, ".claude", "settings.json"), "utf8"));
    assert.strictEqual(claudeSettings.env?.ANTHROPIC_API_KEY, "");
    assert.ok(claudeSettings.env?.ANTHROPIC_BASE_URL, `missing claude baseURL for ${localProvider}`);

    for (const f of walkFiles(home)) {
      const txt = fs.readFileSync(f, "utf8");
      assert.ok(!txt.includes("UKAR_WORKSPACE_ID"), `global workspace pin leaked in ${f}`);
    }
  }
});

test("core profile registers ukar-core-lean only", () => {
  const home = tmpHome();
  registerAll({ harness: "antigravity", profile: "core", root: "/tmp/ukar-repo", home });
  const doc = JSON.parse(fs.readFileSync(path.join(home, ".gemini", "config", "mcp_config.json"), "utf8"));
  assert.deepStrictEqual(Object.keys(doc.mcpServers), ["ukar-core-lean"]);
});

test("buildHttpServerEntries maps split and core profiles without UKAR_WORKSPACE_ID", () => {
  const split = buildHttpServerEntries("split", "https://example.ts.net:6583/", "ukar_live_abc");
  assert.strictEqual(Object.keys(split).length, 7);
  assert.strictEqual(split["ukar-code"].url, "https://example.ts.net:6583/mcp/code");
  assert.strictEqual(split["ukar-code"].headers.Authorization, "Bearer ukar_live_abc");

  const core = buildHttpServerEntries("core", "http://127.0.0.1:6583");
  assert.deepStrictEqual(Object.keys(core), ["ukar-core-lean"]);
  assert.strictEqual(core["ukar-core-lean"].url, "http://127.0.0.1:6583/mcp/core");
  assert.strictEqual(core["ukar-core-lean"].headers, undefined);
  assert.ok(!JSON.stringify(split).includes("UKAR_WORKSPACE_ID"));
});

test("registerAll with transport=http configures all 6 harnesses idempotently and keeps foreign servers", () => {
  const home = tmpHome();
  fs.mkdirSync(path.join(home, ".gemini", "config"), { recursive: true });
  fs.writeFileSync(
    path.join(home, ".gemini", "config", "mcp_config.json"),
    JSON.stringify({ mcpServers: { foreign: { command: "echo" } } }),
  );
  fs.mkdirSync(path.join(home, ".cursor"), { recursive: true });
  fs.writeFileSync(
    path.join(home, ".cursor", "mcp.json"),
    JSON.stringify({ mcpServers: { foreign: { command: "echo" } } }),
  );

  registerAll({
    harness: "all",
    profile: "split",
    transport: "http",
    baseUrl: "http://127.0.0.1:6583",
    apiKey: "ukar_live_test",
    home,
  });
  const codex1 = fs.readFileSync(path.join(home, ".codex", "config.toml"), "utf8");
  registerAll({
    harness: "all",
    profile: "split",
    transport: "http",
    baseUrl: "http://127.0.0.1:6583",
    apiKey: "ukar_live_test",
    home,
  });
  const codex2 = fs.readFileSync(path.join(home, ".codex", "config.toml"), "utf8");
  assert.strictEqual(codex1, codex2);
  assert.ok(codex2.includes('url = "http://127.0.0.1:6583/mcp/code"'));
  assert.ok(codex2.includes('Authorization = "Bearer ukar_live_test"'));

  const ag = JSON.parse(fs.readFileSync(path.join(home, ".gemini", "config", "mcp_config.json"), "utf8"));
  assert.ok(ag.mcpServers.foreign);
  assert.strictEqual(ag.mcpServers["ukar-kanban"].serverUrl, "http://127.0.0.1:6583/mcp/kanban?tool_style=underscore");

  const oc = JSON.parse(fs.readFileSync(path.join(home, ".config", "opencode", "opencode.json"), "utf8"));
  assert.strictEqual(oc.mcp["ukar-code"].type, "remote");
  assert.strictEqual(oc.mcp["ukar-code"].url, "http://127.0.0.1:6583/mcp/code");
  assert.strictEqual(oc.mcp["ukar-code"].headers.Authorization, "Bearer ukar_live_test");

  const claude = JSON.parse(fs.readFileSync(path.join(home, ".claude.json"), "utf8"));
  assert.strictEqual(claude.mcpServers["ukar-data"].type, "http");

  const cursor = JSON.parse(fs.readFileSync(path.join(home, ".cursor", "mcp.json"), "utf8"));
  assert.ok(cursor.mcpServers.foreign);
  assert.strictEqual(cursor.mcpServers["ukar-code"].type, "http");
  assert.strictEqual(cursor.mcpServers["ukar-code"].url, "http://127.0.0.1:6583/mcp/code");
  assert.strictEqual(cursor.mcpServers["ukar-code"].headers.Authorization, "Bearer ukar_live_test");

  const grok = JSON.parse(fs.readFileSync(path.join(home, ".grok", "mcp.json"), "utf8"));
  assert.strictEqual(grok.mcpServers["ukar-security"].type, "http");

  for (const f of walkFiles(home)) {
    assert.ok(!fs.readFileSync(f, "utf8").includes("UKAR_WORKSPACE_ID"), `global pin in ${f}`);
  }
});

test("registerAll with withParabok registers parabok official plugin across all 6 harnesses (stdio and http)", () => {
  const homeStdio = tmpHome();
  registerAll({ harness: "all", transport: "http", withParabok: "stdio", home: homeStdio });
  const claudeStdio = JSON.parse(fs.readFileSync(path.join(homeStdio, ".claude.json"), "utf8"));
  assert.deepStrictEqual(claudeStdio.mcpServers.parabok, { command: "parabok", args: ["mcp"] });
  const ocStdio = JSON.parse(fs.readFileSync(path.join(homeStdio, ".config", "opencode", "opencode.json"), "utf8"));
  assert.deepStrictEqual(ocStdio.mcp.parabok, { type: "local", command: ["parabok", "mcp"], enabled: true });
  const codexStdio = fs.readFileSync(path.join(homeStdio, ".codex", "config.toml"), "utf8");
  assert.ok(codexStdio.includes('[mcp_servers."parabok"]'));
  assert.ok(codexStdio.includes('command = "parabok"'));

  const homeHttp = tmpHome();
  registerAll({
    harness: "all",
    transport: "http",
    withParabok: "http",
    parabokUrl: "http://127.0.0.1:6589/mcp",
    home: homeHttp,
  });
  const agHttp = JSON.parse(fs.readFileSync(path.join(homeHttp, ".gemini", "config", "mcp_config.json"), "utf8"));
  assert.strictEqual(agHttp.mcpServers.parabok.serverUrl, "http://127.0.0.1:6589/mcp");
  const cursorHttp = JSON.parse(fs.readFileSync(path.join(homeHttp, ".cursor", "mcp.json"), "utf8"));
  assert.deepStrictEqual(cursorHttp.mcpServers.parabok, { type: "http", url: "http://127.0.0.1:6589/mcp" });
  const grokHttp = JSON.parse(fs.readFileSync(path.join(homeHttp, ".grok", "mcp.json"), "utf8"));
  assert.deepStrictEqual(grokHttp.mcpServers.parabok, { type: "http", url: "http://127.0.0.1:6589/mcp" });
  const ocHttp = JSON.parse(fs.readFileSync(path.join(homeHttp, ".config", "opencode", "opencode.json"), "utf8"));
  assert.deepStrictEqual(ocHttp.mcp.parabok, { type: "remote", url: "http://127.0.0.1:6589/mcp", enabled: true });
  const codexHttp = fs.readFileSync(path.join(homeHttp, ".codex", "config.toml"), "utf8");
  assert.ok(codexHttp.includes('url = "http://127.0.0.1:6589/mcp"'));

  for (const f of walkFiles(homeHttp)) {
    assert.ok(!fs.readFileSync(f, "utf8").includes("UKAR_WORKSPACE_ID"), `global pin in ${f}`);
  }
});

console.log(`\n${passed} test(s) passed`);
