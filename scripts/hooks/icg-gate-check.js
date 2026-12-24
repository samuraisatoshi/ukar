#!/usr/bin/env node
/**
 * icg-gate-check.js — PreToolUse hook that blocks Edit/Write on IaC files
 * unless the session has completed the ICG checklist for the target env.
 *
 * Blocked patterns: *.tf, cloudbuild*.yaml, manifests/envs/*.yaml, *.envrc
 *
 * The hook reads X-Ukar-Session-ID from the environment and calls icg.gate-check.
 * If the gate is closed or the checklist is incomplete, the hook exits non-zero
 * with a clear error message.
 *
 * Environment variables consumed:
 *   UKAR_ADDR          — ukar-core address (default: 127.0.0.1:6583)
 *   UKAR_API_TOKEN     — optional HMAC token
 *   UKAR_SESSION_ID    — current session ID (injected by SessionStart hook)
 *   UKAR_WORKSPACE_ID  — active workspace (used to derive env)
 *   ICG_GATE_ENV      — explicit env override (optional)
 */

'use strict';

const http = require('http');

// ─── Blocked file patterns ────────────────────────────────────────────────────

const BLOCKED_PATTERNS = [
  /\.tf$/,
  /cloudbuild.*\.yaml$/,
  /manifests\/envs\/[^/]+\/.*\.yaml$/,
  /\.envrc$/,
];

function isIaCFile(path) {
  if (!path) return false;
  return BLOCKED_PATTERNS.some((p) => p.test(path));
}

// ─── Derive env from workspace or path ───────────────────────────────────────

function deriveEnv(path) {
  const override = process.env.ICG_GATE_ENV;
  if (override) return override;
  // Infer from path: manifests/envs/<env>/... or environments/<env>/...
  const m = path && (path.match(/\/envs\/([^/]+)\//) || path.match(/\/environments\/([^/]+)\//));
  if (m) return m[1];
  return 'default';
}

// ─── Call icg.gate-check ─────────────────────────────────────────────────────

function gateCheck(sessionID, env, workspace) {
  return new Promise((resolve, reject) => {
    const addr = process.env.UKAR_ADDR || '127.0.0.1:6583';
    const token = process.env.UKAR_API_TOKEN || '';
    const body = JSON.stringify({ env });
    const headers = {
      'Content-Type': 'application/json',
      'Content-Length': Buffer.byteLength(body),
      'X-Ukar-Session-ID': sessionID,
      'X-Ukar-Workspace': workspace,
    };
    if (token) headers['Authorization'] = `Bearer ${token}`;

    const [host, port] = addr.split(':');
    const req = http.request(
      { host, port: parseInt(port, 10), path: '/tools/icg.gate-check', method: 'POST', headers },
      (res) => {
        let data = '';
        res.on('data', (chunk) => (data += chunk));
        res.on('end', () => {
          try {
            resolve({ status: res.statusCode, body: JSON.parse(data) });
          } catch {
            resolve({ status: res.statusCode, body: {} });
          }
        });
      }
    );
    req.on('error', reject);
    req.write(body);
    req.end();
  });
}

// ─── Main ─────────────────────────────────────────────────────────────────────

async function main() {
  // Read hook input from stdin (Claude Code passes tool info as JSON).
  let input = '';
  for await (const chunk of process.stdin) input += chunk;

  let toolInput = {};
  try {
    toolInput = JSON.parse(input);
  } catch {
    // If we can't parse, don't block.
    process.exit(0);
  }

  const toolName = toolInput.tool_name || '';
  if (!['Edit', 'Write', 'MultiEdit'].includes(toolName)) process.exit(0);

  const filePath =
    toolInput.tool_input?.file_path ||
    toolInput.tool_input?.path ||
    toolInput.tool_input?.new_path ||
    '';

  if (!isIaCFile(filePath)) process.exit(0);

  const sessionID = process.env.UKAR_SESSION_ID || '';
  if (!sessionID) {
    console.error(
      '[icg-gate] BLOCKED: UKAR_SESSION_ID is not set. Set the environment variable before you edit IaC files.'
    );
    process.exit(1);
  }

  const env = deriveEnv(filePath);

  // CD-CORE-WORKSPACE-FAIL-CLOSED: check against the workspace of this folder; outside a workspace, skip.
  const { resolveWorkspaceSync } = await import('../lib/ukar-workspace-resolver.js');
  const workspace = resolveWorkspaceSync(process.cwd());
  if (!workspace) {
    console.error(`[icg-gate] no registered workspace for ${process.cwd()} — skipping`);
    process.exit(0);
  }

  let result;
  try {
    result = await gateCheck(sessionID, env, workspace);
  } catch (err) {
    // ukar-core is unavailable — do not block (fail-open, so development does not stall).
    process.exit(0);
  }

  if (result.status !== 200) process.exit(0);

  const { ok, missing_checks: missing = [], gate_status: gateStatus, violations = [] } = result.body;

  if (ok) process.exit(0);

  const lines = [
    `[icg-gate] BLOCKED: IaC edit is blocked for env="${env}".`,
  ];
  if (gateStatus === 'closed') {
    lines.push(`  Gate closed: ${violations.join('; ')}`);
    lines.push('  Fix the compliance violations before you edit IaC.');
  }
  if (missing && missing.length > 0) {
    lines.push(`  The checklist is not complete. Pending calls: ${missing.join(', ')}`);
    lines.push('  Run the icg_* tools before you edit IaC:');
    if (missing.includes('graph-view'))
      lines.push('    POST /tools/icg.graph-view {"env":"' + env + '"}');
    if (missing.includes('compliance-report'))
      lines.push('    POST /tools/icg.compliance-report {"env":"' + env + '"}  (W2)');
  }

  console.error(lines.join('\n'));
  process.exit(1);
}

main().catch((err) => {
  console.error('[icg-gate] internal error:', err.message);
  process.exit(0); // fail-open
});
