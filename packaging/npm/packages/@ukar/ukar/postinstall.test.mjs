// Tests for postinstall.js's governance registration (CD-NPM-AZURE-ARTIFACTS-GOVERNANCE-PUBLISH).
// Run with: node --test packaging/npm/packages/@ukar/ukar/postinstall.test.mjs
//
// postinstall.js only runs its main() when required as the entry module
// (`require.main === module`), so requiring it here just gives us the
// registration functions to call directly, with HOME/XDG_CONFIG_HOME
// overridden per test so nothing touches the real user profile.

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const require = createRequire(import.meta.url);
const MODULE_PATH = new URL('./postinstall.js', import.meta.url).pathname;
const PKG_DIR = path.dirname(MODULE_PATH);

function withTempHome(t) {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'ukar-postinstall-test-'));
  const prevHome = process.env.HOME;
  const prevXdg = process.env.XDG_CONFIG_HOME;
  process.env.HOME = home;
  delete process.env.XDG_CONFIG_HOME;
  t.after(() => {
    process.env.HOME = prevHome;
    if (prevXdg === undefined) delete process.env.XDG_CONFIG_HOME;
    else process.env.XDG_CONFIG_HOME = prevXdg;
    fs.rmSync(home, { recursive: true, force: true });
  });
  return home;
}

function freshModule() {
  delete require.cache[MODULE_PATH];
  return require(MODULE_PATH);
}

const GOV_DIR = path.join(PKG_DIR, 'governance');
const HOOK_SRC = path.join(GOV_DIR, 'hooks', 'guardrails.js');
const PLUGIN_SRC = path.join(GOV_DIR, 'opencode-plugin', 'ukar.ts');

function hookShipped() { return fs.existsSync(HOOK_SRC); }
function pluginShipped() { return fs.existsSync(PLUGIN_SRC); }

test('registerGuardrailsHook: skips with a clear message when the hook is not shipped', (t) => {
  const home = withTempHome(t);
  const mod = freshModule();
  if (hookShipped()) {
    t.skip('governance/hooks/guardrails.js IS shipped in this checkout — skip-path not exercised here');
    return;
  }
  mod.registerGuardrailsHook();
  assert.equal(fs.existsSync(path.join(home, '.claude', 'settings.json')), false);
});

test('registerGuardrailsHook: registers an idempotent PreToolUse hook when shipped', (t) => {
  if (!hookShipped()) { t.skip('governance/hooks/guardrails.js not built in this checkout — run packaging/package-npm.sh first'); return; }
  const home = withTempHome(t);
  const mod = freshModule();

  mod.registerGuardrailsHook();
  mod.registerGuardrailsHook(); // idempotency: must not duplicate

  const settings = JSON.parse(fs.readFileSync(path.join(home, '.claude', 'settings.json'), 'utf8'));
  const ukarHooks = (settings.hooks.PreToolUse || []).filter((h) => h._ukar);
  assert.equal(ukarHooks.length, 1, 'expected exactly one _ukar-managed PreToolUse entry after two runs');
  assert.equal(ukarHooks[0].matcher, '*');
  assert.match(ukarHooks[0].hooks[0].command, /guardrails\.js$/);
});

test('registerGuardrailsHook: preserves a pre-existing user hook', (t) => {
  if (!hookShipped()) { t.skip('governance/hooks/guardrails.js not built in this checkout'); return; }
  const home = withTempHome(t);
  const settingsPath = path.join(home, '.claude', 'settings.json');
  fs.mkdirSync(path.dirname(settingsPath), { recursive: true });
  fs.writeFileSync(settingsPath, JSON.stringify({ hooks: { PreToolUse: [{ matcher: 'Bash', hooks: [{ type: 'command', command: 'echo user-hook' }] }] } }));
  const mod = freshModule();

  mod.registerGuardrailsHook();

  const settings = JSON.parse(fs.readFileSync(settingsPath, 'utf8'));
  assert.ok(settings.hooks.PreToolUse.some((h) => h.hooks[0].command === 'echo user-hook'), 'user hook must survive');
  assert.ok(settings.hooks.PreToolUse.some((h) => h._ukar), 'ukar hook must be registered');
});

test('registerOpencodePlugin: skips with a clear message when the plugin is not shipped', (t) => {
  const home = withTempHome(t);
  const mod = freshModule();
  if (pluginShipped()) { t.skip('governance/opencode-plugin/ukar.ts IS shipped in this checkout — skip-path not exercised here'); return; }
  mod.registerOpencodePlugin();
  assert.equal(fs.existsSync(path.join(home, '.config', 'opencode', 'plugins', 'ukar.ts')), false);
});

test('registerOpencodePlugin: copies the plugin and persists UKAR_CORE_REPO (idempotent)', (t) => {
  if (!pluginShipped()) { t.skip('governance/opencode-plugin/ukar.ts not built in this checkout — run packaging/package-npm.sh first'); return; }
  const home = withTempHome(t);
  const mod = freshModule();

  mod.registerOpencodePlugin();
  mod.registerOpencodePlugin(); // idempotency: must not duplicate the env block

  const installedPlugin = path.join(home, '.config', 'opencode', 'plugins', 'ukar.ts');
  assert.equal(fs.readFileSync(installedPlugin, 'utf8'), fs.readFileSync(PLUGIN_SRC, 'utf8'));

  if (process.platform === 'win32') {
    // persistUkarCoreRepoWindows shells out to powershell for real on win32 —
    // nothing further to assert here without mocking child_process.
    return;
  }
  const profile = path.join(home, process.platform === 'darwin' ? '.zshrc' : '.bashrc');
  const content = fs.readFileSync(profile, 'utf8');
  const marker = '# UKAR_CORE_REPO managed by UKAR installer begin';
  assert.equal(content.split(marker).length - 1, 1, 'expected exactly one UKAR_CORE_REPO block after two runs');
  assert.match(content, /export UKAR_CORE_REPO="[^"]*@ukar[/\\]ukar"/);
});

test('registerClaudeCode: writes mcpServers to ~/.claude.json, not ~/.claude/settings.json', (t) => {
  const home = withTempHome(t);
  const mod = freshModule();
  const servers = { 'ukar-code': { command: 'node', args: ['/path/to/ukar-code.js'], env: { UKAR_CORE_URL: 'http://127.0.0.1:6583' } } };

  mod.registerClaudeCode(servers);
  mod.registerClaudeCode(servers); // idempotency: must not duplicate or clobber

  const claudeJsonPath = path.join(home, '.claude.json');
  assert.equal(fs.existsSync(claudeJsonPath), true, '~/.claude.json must be created');
  const claudeJson = JSON.parse(fs.readFileSync(claudeJsonPath, 'utf8'));
  assert.deepEqual(claudeJson.mcpServers, servers);

  assert.equal(fs.existsSync(path.join(home, '.claude', 'settings.json')), false, 'mcpServers must not land in ~/.claude/settings.json');
});

test('registerClaudeCode: preserves pre-existing ~/.claude.json content and other mcpServers entries', (t) => {
  const home = withTempHome(t);
  const claudeJsonPath = path.join(home, '.claude.json');
  fs.writeFileSync(claudeJsonPath, JSON.stringify({ someOtherSetting: true, mcpServers: { 'pre-existing': { command: 'x' } } }));
  const mod = freshModule();

  mod.registerClaudeCode({ 'ukar-kanban': { command: 'node', args: ['/path/to/ukar-kanban.js'], env: {} } });

  const claudeJson = JSON.parse(fs.readFileSync(claudeJsonPath, 'utf8'));
  assert.equal(claudeJson.someOtherSetting, true, 'unrelated top-level keys must survive');
  assert.ok(claudeJson.mcpServers['pre-existing'], 'pre-existing mcpServers entries must survive');
  assert.ok(claudeJson.mcpServers['ukar-kanban'], 'new mcpServers entry must be added');
});

