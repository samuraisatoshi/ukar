#!/usr/bin/env node
// install-service.js — Cross-platform ukar-core service installer (ESM)
// Supports: macOS (launchd), Linux (systemd user), Windows (Task Scheduler)
// Usage: node scripts/install-service.js [--install|--uninstall|--status|--print-env]

import { execFileSync } from 'node:child_process';
import { existsSync, mkdirSync, writeFileSync, unlinkSync, readFileSync } from 'node:fs';
import { homedir, platform } from 'node:os';
import { join, dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

// ── Constants ─────────────────────────────────────────────────────────────────

const SERVICE_NAME = 'ukar-core';
const BUNDLE_ID    = 'dev.ukar.core';
const SCRIPT_DIR   = dirname(fileURLToPath(import.meta.url));
const PROJECT_ROOT = resolve(SCRIPT_DIR, '..');

/** @typedef {'darwin'|'linux'|'win32'} SupportedPlatform */
/** @typedef {'install'|'uninstall'|'status'|'print-env'} Action */

// ── Environment resolution ────────────────────────────────────────────────────

// loadUkarEnvFile mirrors start-ukar.sh: ~/.ukar/env is written by the setup
// wizard (ukar-cli/ukar-install) and must be picked up here too, or a service
// installed before/without an interactive shell session never sees it.
// Existing process.env values win (same precedence as start-ukar.sh).
function loadUkarEnvFile() {
  const envPath = join(homedir(), '.ukar', 'env');
  if (!existsSync(envPath)) return;
  for (const line of readFileSync(envPath, 'utf8').split('\n')) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith('#')) continue;
    const eq = trimmed.indexOf('=');
    if (eq === -1) continue;
    const key = trimmed.slice(0, eq);
    if (process.env[key] === undefined) process.env[key] = trimmed.slice(eq + 1);
  }
}

function resolveEnv() {
  const fileBasePath = process.env.FILE_BASE_PATH ?? PROJECT_ROOT;
  const env = {
    UKAR_ADDR:               process.env.UKAR_ADDR               ?? '127.0.0.1:6583',
    OLLAMA_URL:             process.env.OLLAMA_URL              ?? '',
    VAULT_BASE_PATH:        process.env.VAULT_BASE_PATH         ?? '',
    HANDOFF_BASE_PATH:      process.env.HANDOFF_BASE_PATH       ?? '',
    UKAR_ORACLE_GUIDES_PATH: process.env.UKAR_ORACLE_GUIDES_PATH  ?? join(PROJECT_ROOT, 'docs', 'oracle-guides'),
    UKAR_PG_DSN:             process.env.UKAR_PG_DSN              ?? 'postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable',
    UKAR_WORKSPACE_ID:       process.env.UKAR_WORKSPACE_ID        ?? 'default',
    FILE_BASE_PATH:         fileBasePath,
    UKAR_ANALYZE_BASE:       process.env.UKAR_ANALYZE_BASE        ?? fileBasePath,
    UKAR_AGENTS_PATH:        process.env.UKAR_AGENTS_PATH         ?? join(PROJECT_ROOT, 'ukar-agents.yaml'),
    WORKTREE_BASE_PATH:     process.env.WORKTREE_BASE_PATH      ?? join(PROJECT_ROOT, '.claude', 'worktrees'),
    REPO_ROOT:              process.env.REPO_ROOT               ?? PROJECT_ROOT,
    GRADLE_BASE_PATH:       process.env.GRADLE_BASE_PATH        ?? join(PROJECT_ROOT, '.ukar', 'gradle'),
  };
  // Propagate the Ollama generation model tiers to the installed service when
  // set (populated from ~/.ukar/env by loadUkarEnvFile). Omitted when unset so the
  // service env stays clean and ukar-core falls back to its own local defaults
  // (CD-INSTALL-OLLAMA-TIER-CONFIG).
  for (const k of [
    'UKAR_AI_PROVIDER', 'UKAR_AI_PROVIDERS_PATH', 'UKAR_AI_CONFIG_PATH',
    'OLLAMA_API_KEY', 'OPENCODE_API_KEY', 'XAI_API_KEY', 'GEMINI_API_KEY', 'OPENROUTER_API_KEY',
    'UKAR_AI_ROLE_EMBED_PROVIDER', 'UKAR_AI_ROLE_EMBED_MODEL',
    'OLLAMA_EMBED_MODEL', 'OLLAMA_SIMPLE_MODEL', 'OLLAMA_REASONING_MODEL', 'OLLAMA_DEDUP_TRIAGE_MODEL',
    'MAGNITUDE_URL', 'MAGNITUDE_API_KEY', 'MAGNITUDE_MODEL', 'MAGNITUDE_SIMPLE_MODEL',
    'MAGNITUDE_REASONING_MODEL', 'MAGNITUDE_SUMMARY_MODEL', 'MAGNITUDE_EMBED_MODEL',
    'MAGNITUDE_REASONING_EFFORT', 'MAGNITUDE_SIMPLE_REASONING_EFFORT',
    'TIPITI_BIN',
  ]) {
    if (process.env[k]) env[k] = process.env[k];
  }
  return env;
}


function resolveBinaryPath() {
  // bin/ukar-core(.exe) is checked FIRST — it's where every real packaged
  // install (zip/tar.gz/npm) actually ships the binary (packaging/package.sh's
  // pkg_dir/bin/). dist/* is a dev-checkout-only fallback from `make build`
  // (CD-INSTALLER-AUTOSTART-SERVICE-DEFAULT: this was previously the ONLY set
  // of candidates checked, so the background-service step always failed on a
  // real install — never caught earlier because the step was never selected
  // by default).
  const ext = platform() === 'win32' ? '.exe' : '';
  const candidates = [
    join(PROJECT_ROOT, 'bin', `${SERVICE_NAME}${ext}`),
    join(PROJECT_ROOT, 'dist', `${SERVICE_NAME}${ext}`),
    join(PROJECT_ROOT, 'dist', `${SERVICE_NAME}-new${ext}`),
    join(PROJECT_ROOT, `${SERVICE_NAME}${ext}`),
  ];
  for (const p of candidates) {
    if (existsSync(p)) return p;
  }
  throw new Error(
    `Binary '${SERVICE_NAME}' not found. Build first: make build`,
  );
}

// ── CLI parsing ───────────────────────────────────────────────────────────────

/** @returns {Action} */
function parseAction() {
  const arg = process.argv[2];
  if (arg === '--install')   return 'install';
  if (arg === '--uninstall') return 'uninstall';
  if (arg === '--status')    return 'status';
  if (arg === '--print-env') return 'print-env';
  console.error('Usage: node scripts/install-service.js [--install|--uninstall|--status|--print-env]');
  process.exit(1);
}

// ── Platform detection ────────────────────────────────────────────────────────

/** @returns {SupportedPlatform} */
function detectPlatform() {
  const p = platform();
  if (p === 'darwin' || p === 'linux' || p === 'win32') return p;
  throw new Error(`Unsupported platform: ${p}. Supported: macOS, Linux, Windows`);
}

// ── Helpers ───────────────────────────────────────────────────────────────────

function ensureDir(dir) {
  if (!existsSync(dir)) mkdirSync(dir, { recursive: true });
}

/** Run a command safely using array args (no shell injection). */
function run(file, args, opts = {}) {
  return execFileSync(file, args, { encoding: 'utf8', stdio: 'pipe', ...opts });
}

function tryRun(file, args, opts = {}) {
  try {
    return { ok: true, output: run(file, args, opts) };
  } catch (err) {
    return { ok: false, output: err.message };
  }
}

// ── macOS — launchd ───────────────────────────────────────────────────────────

function macosInstallerPaths() {
  const plistDir  = join(homedir(), 'Library', 'LaunchAgents');
  const plistPath = join(plistDir, `${BUNDLE_ID}.plist`);
  return { plistDir, plistPath };
}

export function macosGeneratePlist(binPath, env) {
  const envEntries = Object.entries(env)
    .filter(([, v]) => v !== '')
    .map(([k, v]) => `\t\t<key>${k}</key>\n\t\t<string>${v}</string>`)
    .join('\n');

  return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"
  "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
\t<key>Label</key>
\t<string>${BUNDLE_ID}</string>
\t<key>WorkingDirectory</key>
\t<string>${PROJECT_ROOT}</string>
\t<key>ProgramArguments</key>
\t<array>
\t\t<string>${binPath}</string>
\t</array>
\t<key>EnvironmentVariables</key>
\t<dict>
${envEntries}
\t</dict>
\t<key>KeepAlive</key>
\t<true/>
\t<key>RunAtLoad</key>
\t<true/>
\t<key>StandardOutPath</key>
\t<string>/tmp/${SERVICE_NAME}.log</string>
\t<key>StandardErrorPath</key>
\t<string>/tmp/${SERVICE_NAME}.err.log</string>
</dict>
</plist>
`;
}

const macosInstaller = {
  install(binPath, env) {
    const { plistDir, plistPath } = macosInstallerPaths();
    ensureDir(plistDir);
    const plist = macosGeneratePlist(binPath, env);
    writeFileSync(plistPath, plist, 'utf8');

    // Unload first in case already loaded, ignore errors
    tryRun('launchctl', ['unload', plistPath]);
    run('launchctl', ['load', '-w', plistPath]);

    console.log(`[macOS] Service installed: ${plistPath}`);
    console.log(`[macOS] launchd job loaded: ${BUNDLE_ID}`);
  },

  uninstall() {
    const { plistPath } = macosInstallerPaths();
    if (!existsSync(plistPath)) {
      console.log('[macOS] Service not installed — nothing to remove.');
      return;
    }
    tryRun('launchctl', ['unload', '-w', plistPath]);
    unlinkSync(plistPath);
    console.log(`[macOS] Service removed: ${plistPath}`);
  },

  status() {
    const { plistPath } = macosInstallerPaths();
    console.log(`Plist   : ${plistPath} — ${existsSync(plistPath) ? 'EXISTS' : 'NOT FOUND'}`);
    const { ok, output } = tryRun('launchctl', ['list', BUNDLE_ID]);
    console.log(`launchctl:\n${ok ? output : `  Not loaded (${output})`}`);
  },
};

// ── Linux — systemd user unit ─────────────────────────────────────────────────

function linuxInstallerPaths() {
  const unitDir  = join(homedir(), '.config', 'systemd', 'user');
  const unitPath = join(unitDir, `${SERVICE_NAME}.service`);
  return { unitDir, unitPath };
}

export function linuxGenerateUnit(binPath, env) {
  const envLines = Object.entries(env)
    .filter(([, v]) => v !== '')
    .map(([k, v]) => `Environment="${k}=${v}"`)
    .join('\n');

  return `[Unit]
Description=UKAR Core — Ukar MCP server
After=network.target

[Service]
Type=simple
WorkingDirectory=${PROJECT_ROOT}
ExecStart=${binPath}
Restart=on-failure
RestartSec=5s
${envLines}
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=default.target
`;
}

const linuxInstaller = {
  install(binPath, env) {
    const { unitDir, unitPath } = linuxInstallerPaths();
    ensureDir(unitDir);
    writeFileSync(unitPath, linuxGenerateUnit(binPath, env), 'utf8');

    run('systemctl', ['--user', 'daemon-reload']);
    run('systemctl', ['--user', 'enable', '--now', `${SERVICE_NAME}.service`]);

    console.log(`[Linux] Service installed: ${unitPath}`);
    console.log(`[Linux] systemd user unit enabled and started.`);
  },

  uninstall() {
    const { unitPath } = linuxInstallerPaths();
    if (!existsSync(unitPath)) {
      console.log('[Linux] Service not installed — nothing to remove.');
      return;
    }
    tryRun('systemctl', ['--user', 'stop', `${SERVICE_NAME}.service`]);
    tryRun('systemctl', ['--user', 'disable', `${SERVICE_NAME}.service`]);
    unlinkSync(unitPath);
    tryRun('systemctl', ['--user', 'daemon-reload']);
    console.log(`[Linux] Service removed: ${unitPath}`);
  },

  status() {
    const { unitPath } = linuxInstallerPaths();
    console.log(`Unit   : ${unitPath} — ${existsSync(unitPath) ? 'EXISTS' : 'NOT FOUND'}`);
    const { ok, output } = tryRun('systemctl', ['--user', 'status', `${SERVICE_NAME}.service`]);
    console.log(ok ? output : `  Not running (${output})`);
  },
};

// ── Windows — Task Scheduler ──────────────────────────────────────────────────

function windowsInstallerPaths() {
  const base        = process.env.LOCALAPPDATA ?? join(homedir(), 'AppData', 'Local');
  const taskXmlPath = join(base, 'Ukar', `${SERVICE_NAME}-task.xml`);
  const wrapperPath = join(base, 'Ukar', `${SERVICE_NAME}-start.cmd`);
  return { taskXmlPath, wrapperPath };
}

/** Wrapper CMD sets env vars then exec the binary — avoids Task Scheduler XML env limitations. */
function windowsGenerateWrapper(binPath, env) {
  const setLines = Object.entries(env)
    .filter(([, v]) => v !== '')
    .map(([k, v]) => `SET "${k}=${v}"`)
    .join('\r\n');

  return `@ECHO OFF\r\n${setLines}\r\nSTART "" /B "${binPath}"\r\n`;
}

function windowsGenerateTaskXml(wrapperPath) {
  return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.4" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>UKAR Core MCP Server (Ukar)</Description>
    <URI>\\Ukar\\${SERVICE_NAME}</URI>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>
    </LogonTrigger>
  </Triggers>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>999</Count>
    </RestartOnFailure>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>cmd.exe</Command>
      <Arguments>/C "${wrapperPath}"</Arguments>
      <WorkingDirectory>${PROJECT_ROOT}</WorkingDirectory>
    </Exec>
  </Actions>
  <Principals>
    <Principal id="Author">
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
</Task>
`;
}

const windowsInstaller = {
  install(binPath, env) {
    const { taskXmlPath, wrapperPath } = windowsInstallerPaths();
    ensureDir(dirname(taskXmlPath));
    writeFileSync(wrapperPath, windowsGenerateWrapper(binPath, env), 'utf8');
    writeFileSync(taskXmlPath, windowsGenerateTaskXml(wrapperPath), 'utf16le');

    // /F forces overwrite if task already exists
    run('schtasks', [
      '/Create',
      '/TN', `Ukar\\${SERVICE_NAME}`,
      '/XML', taskXmlPath,
      '/F',
    ]);

    console.log(`[Windows] Wrapper : ${wrapperPath}`);
    console.log(`[Windows] Task XML: ${taskXmlPath}`);
    console.log(`[Windows] Service installed via Task Scheduler: Ukar\\${SERVICE_NAME}`);
  },

  uninstall() {
    const { taskXmlPath, wrapperPath } = windowsInstallerPaths();
    const { ok, output } = tryRun('schtasks', [
      '/Delete',
      '/TN', `Ukar\\${SERVICE_NAME}`,
      '/F',
    ]);
    if (!ok) {
      console.log(`[Windows] Task not found or already removed (${output})`);
    } else {
      console.log('[Windows] Task Scheduler entry removed.');
    }
    for (const p of [taskXmlPath, wrapperPath]) {
      if (existsSync(p)) { unlinkSync(p); console.log(`[Windows] Removed: ${p}`); }
    }
  },

  status() {
    const { taskXmlPath, wrapperPath } = windowsInstallerPaths();
    console.log(`Task XML: ${taskXmlPath} — ${existsSync(taskXmlPath) ? 'EXISTS' : 'NOT FOUND'}`);
    console.log(`Wrapper : ${wrapperPath} — ${existsSync(wrapperPath) ? 'EXISTS' : 'NOT FOUND'}`);
    const { ok, output } = tryRun('schtasks', [
      '/Query',
      '/TN', `Ukar\\${SERVICE_NAME}`,
      '/FO', 'LIST',
    ]);
    console.log(ok ? output : `  Task not registered (${output})`);
  },
};

// ── Installer factory (DDD: platform port) ────────────────────────────────────

function createInstaller(p) {
  if (p === 'darwin') return macosInstaller;
  if (p === 'linux')  return linuxInstaller;
  if (p === 'win32')  return windowsInstaller;
  throw new Error(`No installer for platform: ${p}`);
}

// ── Main ──────────────────────────────────────────────────────────────────────

// Exported for install-service.test.js (CD-INSTALLER-AUTOSTART-SERVICE-DEFAULT):
// binary resolution needs a no-side-effect unit test — main() below always
// has real side effects (launchd/systemd/Task Scheduler registration), so it
// stays guarded to run only when this file is the actual CLI entrypoint.
export { resolveBinaryPath, resolveEnv };

function main() {
  loadUkarEnvFile();

  const action    = parseAction();
  const p         = detectPlatform();
  const installer = createInstaller(p);

  console.log(`Platform : ${p}`);
  console.log(`Action   : ${action}`);

  if (action === 'print-env') {
    console.log(JSON.stringify(resolveEnv(), null, 2));
    return;
  }

  if (action === 'status') {
    installer.status();
    return;
  }

  if (action === 'uninstall') {
    installer.uninstall();
    return;
  }

  // install
  const binPath = resolveBinaryPath();
  const env     = resolveEnv();

  console.log(`Binary   : ${binPath}`);
  console.log(`UKAR_ADDR : ${env.UKAR_ADDR}`);

  installer.install(binPath, env);
  console.log('\nService installed and started successfully.');
}

if (import.meta.url === `file://${process.argv[1]}`) {
  main();
}
