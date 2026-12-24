#!/usr/bin/env node
'use strict';
// ukar-code — cross-platform launcher for Claude Code with UKAR OTel telemetry.
//
// Sets CLAUDE_CODE_ENABLE_TELEMETRY=1 and OTEL_* exporter vars in the child
// process environment before spawning `claude`. Existing env vars are never
// overwritten — the user's environment always wins.
//
// Usage: ukar-code [claude args...]
//   e.g.  ukar-code --version
//         ukar-code "fix this bug"

const { spawn } = require('child_process');

const ukarCoreUrl = process.env.UKAR_CORE_URL || 'http://127.0.0.1:6583';

// Build the augmented environment — set only if not already present.
function setIfAbsent(env, key, value) {
  if (!env[key]) env[key] = value;
}

const childEnv = Object.assign({}, process.env);
setIfAbsent(childEnv, 'CLAUDE_CODE_ENABLE_TELEMETRY', '1');
setIfAbsent(childEnv, 'OTEL_LOGS_EXPORTER', 'otlp');
setIfAbsent(childEnv, 'OTEL_EXPORTER_OTLP_PROTOCOL', 'http/json');
setIfAbsent(childEnv, 'OTEL_EXPORTER_OTLP_ENDPOINT', ukarCoreUrl);

// Resolve workspace attribution from UKAR_WORKSPACE_ID if set.
const wsId = process.env.UKAR_WORKSPACE_ID;
if (wsId) {
  setIfAbsent(childEnv, 'OTEL_RESOURCE_ATTRIBUTES',
    'ukar.workspace_id=' + wsId);
}

const claudeArgs = process.argv.slice(2);
const child = spawn('claude', claudeArgs, {
  stdio: 'inherit',
  env: childEnv,
  // shell: false — direct exec, no shell injection risk
});

child.on('error', (err) => {
  if (err.code === 'ENOENT') {
    process.stderr.write(
      '[ukar-code] claude CLI not found. Install it with:\n' +
      '  npm install -g @anthropic-ai/claude-code\n'
    );
  } else {
    process.stderr.write('[ukar-code] spawn error: ' + err.message + '\n');
  }
  process.exitCode = 1;
});

child.on('close', (code) => {
  process.exitCode = code !== null ? code : 1;
});
