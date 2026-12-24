'use strict';
// @ukar/ukar postinstall — wires the installed platform binary + MCP bundles into
// the user's Claude Code and/or OpenCode CLI configs.
//
// Flags:
//   --client=claude-code   register only Claude Code (default: both)
//   --client=opencode      register only OpenCode
//   --client=both          register both (default)
//   --yes / -y             non-interactive (no prompts)

const fs = require('fs');
const os = require('os');
const path = require('path');

const args = process.argv.slice(2);
const clientArg = (args.find(a => a.startsWith('--client=')) || '').split('=')[1] || 'both';
const CLIENT = ['claude-code', 'opencode', 'both'].includes(clientArg) ? clientArg : 'both';

const plt = process.platform;
const arch = process.arch;
const sfx = (() => {
  if (plt === 'darwin' && arch === 'arm64') return 'darwin-arm64';
  if (plt === 'darwin' && arch === 'x64') return 'darwin-x64';
  if (plt === 'linux' && arch === 'x64') return 'linux-x64';
  if (plt === 'linux' && arch === 'arm64') return 'linux-arm64';
  if (plt === 'win32' && arch === 'x64') return 'win32-x64';
  return null;
})();

function pkgDir(name) {
  try { return path.dirname(require.resolve(name + '/package.json')); }
  catch (_) { return null; }
}

function writeJsonMerge(file, mutate) {
  try {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    let cfg = {};
    if (fs.existsSync(file)) { try { cfg = JSON.parse(fs.readFileSync(file, 'utf8')); } catch (_) {} }
    fs.writeFileSync(file, JSON.stringify(mutate(cfg), null, 2));
    console.log('[ukar] configured ' + file);
  } catch (e) { console.warn('[ukar] could not write ' + file + ': ' + e.message); }
}

function registerClaudeCode(servers) {
  writeJsonMerge(path.join(os.homedir(), '.claude.json'), (cfg) => {
    cfg.mcpServers = Object.assign({}, cfg.mcpServers, servers);
    return cfg;
  });
}

function registerOpenCode(servers) {
  const cfgHome = process.env.XDG_CONFIG_HOME || path.join(os.homedir(), '.config');
  writeJsonMerge(path.join(cfgHome, 'opencode', 'opencode.json'), (cfg) => {
    cfg['$schema'] = cfg['$schema'] || 'https://opencode.ai/config.json';
    cfg.mcp = cfg.mcp || {};
    for (const [name, s] of Object.entries(servers)) {
      cfg.mcp[name] = { type: 'local', command: [s.command].concat(s.args), environment: s.env, enabled: true };
    }
    return cfg;
  });
}

// registerGuardrailsHook wires scripts/hooks/guardrails.js (shipped in this
// package under governance/hooks/, since an npm-only install has no repo
// checkout to point at) into ~/.claude/settings.json as a PreToolUse hook —
// the same enforcement ("no code change without an active cardtask") the
// zip/tar.gz and TUI installers register (CD-INSTALLER-GOVERNANCE-OPENCODE-PARITY
// / CD-INSTALLER-TUI-GOVERNANCE-PARITY / CD-NPM-AZURE-ARTIFACTS-GOVERNANCE-PUBLISH).
// Idempotent via the _ukar marker: a stale entry is stripped before re-adding,
// so reinstalling/upgrading never duplicates it.
function registerGuardrailsHook() {
  const hookSrc = path.join(__dirname, 'governance', 'hooks', 'guardrails.js');
  if (!fs.existsSync(hookSrc)) {
    console.warn('[ukar] governance hook not in package — skipping Claude Code guardrails registration');
    return;
  }
  writeJsonMerge(path.join(os.homedir(), '.claude', 'settings.json'), (cfg) => {
    cfg.hooks = cfg.hooks || {};
    cfg.hooks.PreToolUse = (cfg.hooks.PreToolUse || []).filter((h) => !h._ukar);
    cfg.hooks.PreToolUse.push({ _ukar: true, matcher: '*', hooks: [{ type: 'command', command: 'node ' + hookSrc }] });
    return cfg;
  });
  console.log('[ukar] guardrails.js registered as a PreToolUse hook');
}

const UKAR_CORE_REPO_BEGIN = '# UKAR_CORE_REPO managed by UKAR installer begin';
const UKAR_CORE_REPO_END = '# UKAR_CORE_REPO managed by UKAR installer end';

// persistUkarCoreRepoUnix appends an idempotent, delimited UKAR_CORE_REPO
// export block to the shell profile (zsh on macOS, bash on Linux) — a stale
// block is stripped by its markers first, so reinstalling never duplicates it.
function persistUkarCoreRepoUnix(repoRoot) {
  const profile = path.join(os.homedir(), plt === 'darwin' ? '.zshrc' : '.bashrc');
  let existing = '';
  try { existing = fs.readFileSync(profile, 'utf8'); } catch (_) {}
  const begin = existing.indexOf(UKAR_CORE_REPO_BEGIN);
  if (begin !== -1) {
    const end = existing.indexOf(UKAR_CORE_REPO_END);
    if (end !== -1) existing = existing.slice(0, begin) + existing.slice(end + UKAR_CORE_REPO_END.length);
  }
  const block = '\n' + UKAR_CORE_REPO_BEGIN + '\nexport UKAR_CORE_REPO="' + repoRoot + '"\n' + UKAR_CORE_REPO_END + '\n';
  try {
    fs.writeFileSync(profile, existing + block);
    console.log('[ukar] UKAR_CORE_REPO persisted in ' + profile);
  } catch (e) { console.warn('[ukar] could not persist UKAR_CORE_REPO: ' + e.message); }
}

// persistUkarCoreRepoWindows sets UKAR_CORE_REPO as a User-scope environment
// variable (registry-backed, survives reboots) — no shell-profile concept on
// Windows, so this shells out to PowerShell, mirroring install.ps1 /
// internal/installer/register.go's persistUKARCoreRepoWindows.
function persistUkarCoreRepoWindows(repoRoot) {
  try {
    const { execFileSync } = require('child_process');
    const escaped = repoRoot.replace(/'/g, "''");
    execFileSync('powershell', ['-NoProfile', '-Command', "[System.Environment]::SetEnvironmentVariable('UKAR_CORE_REPO', '" + escaped + "', 'User')"]);
    console.log('[ukar] UKAR_CORE_REPO persisted as a Windows user environment variable');
  } catch (e) { console.warn('[ukar] could not persist UKAR_CORE_REPO: ' + e.message); }
}

// registerOpencodePlugin copies the governance plugin shipped in this package
// (governance/opencode-plugin/ukar.ts) into OpenCode's global plugin directory
// and persists UKAR_CORE_REPO pointing at this package's own install root —
// the npm install has no separate repo checkout, so the package must be
// self-sufficient (CD-NPM-AZURE-ARTIFACTS-GOVERNANCE-PUBLISH).
function registerOpencodePlugin() {
  const pluginSrc = path.join(__dirname, 'governance', 'opencode-plugin', 'ukar.ts');
  if (!fs.existsSync(pluginSrc)) {
    console.warn('[ukar] opencode governance plugin not in package — skipping');
    return;
  }
  const cfgHome = process.env.XDG_CONFIG_HOME || path.join(os.homedir(), '.config');
  const pluginDir = path.join(cfgHome, 'opencode', 'plugins');
  try {
    fs.mkdirSync(pluginDir, { recursive: true });
    fs.copyFileSync(pluginSrc, path.join(pluginDir, 'ukar.ts'));
    console.log('[ukar] opencode governance plugin registered (' + pluginDir + '/ukar.ts)');
  } catch (e) {
    console.warn('[ukar] could not install opencode plugin: ' + e.message);
    return;
  }
  if (plt === 'win32') persistUkarCoreRepoWindows(__dirname);
  else persistUkarCoreRepoUnix(__dirname);
}

function registerClis(mcpBundleDir) {
  const serverNames = ['ukar-kanban', 'ukar-code', 'ukar-workspace', 'ukar-system', 'ukar-data', 'ukar-infra', 'ukar-security'];
  const wsId = process.env.UKAR_WORKSPACE_ID || 'default';
  const env = { UKAR_CORE_URL: 'http://127.0.0.1:6583', UKAR_WORKSPACE_ID: wsId };
  const servers = {};
  for (const s of serverNames) {
    const js = path.join(mcpBundleDir, s + '.js');
    if (fs.existsSync(js)) servers[s] = { command: 'node', args: [js], env };
  }
  if (Object.keys(servers).length === 0) {
    console.warn('[ukar] no MCP bundles found in ' + mcpBundleDir + ' — skipping CLI registration');
    return;
  }
  if (CLIENT === 'claude-code' || CLIENT === 'both') registerClaudeCode(servers);
  if (CLIENT === 'opencode'    || CLIENT === 'both') registerOpenCode(servers);
}

function main() {
  console.log('[ukar] registering for client: ' + CLIENT);

  if (!sfx) {
    console.warn('[ukar] unsupported platform ' + plt + '/' + arch + ' — skipping binary wiring');
  } else {
    const coreDir = pkgDir('@ukar/ukar-core-' + sfx);
    const binName = plt === 'win32' ? 'ukar-core.exe' : 'ukar-core';
    const coreBin = coreDir ? path.join(coreDir, 'bin', binName) : null;
    console.log('[ukar] core binary: ' + (coreBin && fs.existsSync(coreBin) ? coreBin : '(platform package @ukar/ukar-core-' + sfx + ' not installed)'));
  }

  const mcpDir = pkgDir('@ukar/ukar-mcp');
  if (mcpDir) registerClis(path.join(mcpDir, 'mcp'));
  else console.warn('[ukar] @ukar/ukar-mcp not found — skipping CLI registration');

  if (CLIENT === 'claude-code' || CLIENT === 'both') registerGuardrailsHook();
  if (CLIENT === 'opencode'    || CLIENT === 'both') registerOpencodePlugin();

  console.log('');
  console.log('[ukar] installed for: ' + CLIENT + '. Next steps:');
  console.log('[ukar]   1) install system deps (Postgres+pgvector, Ollama+models, JRE):');
  console.log('[ukar]      run `ukar-core setup` (or see the Distribution wiki page for manual steps)');
  console.log('[ukar]   2) start ukar-core, then use Claude Code or opencode.');
  if (CLIENT === 'claude-code' || CLIENT === 'both') {
    console.log('[ukar]   3) Claude Code: the guardrails.js PreToolUse hook is registered — restart Claude Code to pick it up.');
  }
  if (CLIENT === 'opencode' || CLIENT === 'both') {
    console.log('[ukar]   4) OpenCode: the governance plugin is registered — open a new shell (UKAR_CORE_REPO was just set) before using OpenCode.');
  }
}

if (require.main === module) main();

module.exports = {
  registerClaudeCode,
  registerGuardrailsHook,
  registerOpencodePlugin,
  persistUkarCoreRepoUnix,
  persistUkarCoreRepoWindows,
  registerClis,
  writeJsonMerge,
  pkgDir,
};
