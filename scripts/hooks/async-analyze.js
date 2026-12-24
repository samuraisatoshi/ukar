#!/usr/bin/env node
// async-analyze.js (CD-GRAPHIFY-005)
// Triggered by post-commit.sh (detached) after source-code commits.
// Pipeline: detect changed paths → analyze-async → poll status → rag-index.
// Non-blocking: exits 0 on any error after logging to stdout.

'use strict';

const http = require('http');
const fs   = require('fs');
const os   = require('os');
const path = require('path');

const REPO_ROOT    = process.argv[2] || process.cwd();
const UKAR_ADDR     = process.env.UKAR_ADDR || '127.0.0.1:6583';
const UKAR_PORT     = UKAR_ADDR.replace(/^.*:/, '');
// Set in main() from the env or the repo folder; never a fixed workspace.
let WORKSPACE_ID = '';

// EP-118 W4: debounce per workspace — coalesce rapid commits into one analyze.
const DEBOUNCE_MS = 20_000;
// Backoff config for poll loop. Analyze is fast now (graph only; embedding is a
// background worker, EP-118 W1/W2), so the timeout is shorter than before.
const POLL_CAP_MS     = 15_000;
const POLL_TIMEOUT_MS = 60_000;

// debounced returns true (and refreshes the marker) when an analyze for this
// workspace ran within DEBOUNCE_MS — the caller should skip.
function debounced() {
  const dir = path.join(os.homedir(), '.ukar', 'analyze-debounce');
  const marker = path.join(dir, WORKSPACE_ID.replace(/[^A-Za-z0-9_.-]/g, '_'));
  try {
    if (Date.now() - fs.statSync(marker).mtimeMs < DEBOUNCE_MS) return true;
  } catch { /* no marker yet */ }
  try {
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(marker, String(Date.now()));
  } catch { /* best-effort */ }
  return false;
}

// ---------------------------------------------------------------------------
// Main
// ---------------------------------------------------------------------------

async function main() {
  // CD-WORKSPACE-GLOBAL-PIN: env, else the workspace of the repo folder; none → skip.
  const { resolveWorkspaceSync } = await import('../lib/ukar-workspace-resolver.js');
  WORKSPACE_ID = resolveWorkspaceSync(REPO_ROOT);
  if (!WORKSPACE_ID) {
    log(`no registered workspace for ${REPO_ROOT} — skipping (run workspace_register there)`);
    return;
  }
  log(`workspace=${WORKSPACE_ID} root=${REPO_ROOT}`);

  // T00 — debounce: coalesce rapid commits into a single analyze (EP-118 W4).
  if (debounced()) {
    log(`debounced: analyze for ${WORKSPACE_ID} ran < ${DEBOUNCE_MS / 1000}s ago — skipping`);
    return;
  }

  // T01 — start analyze-async
  const analyzeResp = await httpPost('/tools/domainmap.analyze-async', {
    workspace_id: WORKSPACE_ID,
    root: REPO_ROOT,
  });
  if (!analyzeResp) {
    log('analyze-async: no response (ukar-core unreachable?) — skipping');
    return;
  }
  const { job_id: jobId, status: startStatus } = analyzeResp;
  // No job id = capacity refusal (429) or any other non-start: best-effort skip;
  // the next commit re-triggers (CD-DOMAINMAP-ASYNC-CAP-SKIP-SILENT).
  if (!jobId) {
    log(`analyze-async: no job started (${analyzeResp.error || startStatus || 'unknown'}) — skipping`);
    return;
  }
  log(`analyze-async: ${startStatus} job_id=${jobId}`);

  // T02 — poll status with exponential backoff
  const done = await pollUntilDone(jobId);
  if (!done) {
    log('analyze-async: timeout after 120s — rag-index skipped');
    return;
  }
  log(`analyze-async: done entities=${done.entity_count} relations=${done.relation_count}`);

  // T03 — trigger rag-index
  const ragResp = await httpPost('/tools/domainmap.rag-index', {
    workspace_id: WORKSPACE_ID,
  });
  if (!ragResp) {
    log('rag-index: no response — skipping');
    return;
  }
  log(`rag-index: ${ragResp.status} job_id=${ragResp.job_id}`);
}

// ---------------------------------------------------------------------------
// Poll loop (T02)
// ---------------------------------------------------------------------------

async function pollUntilDone(jobId) {
  const deadline = Date.now() + POLL_TIMEOUT_MS;
  let delay = 1000;

  while (Date.now() < deadline) {
    await sleep(delay);
    delay = Math.min(delay * 2, POLL_CAP_MS);

    const status = await httpPost('/tools/domainmap.analyze-status', {
      job_id: jobId,
      workspace_id: WORKSPACE_ID,
    });
    if (!status) continue;

    if (status.status === 'done') return status;
    if (status.status === 'error') {
      log(`analyze-async error: ${status.error}`);
      return null;
    }
    log(`analyze-async: still running (${status.status})…`);
  }
  return null;
}

// ---------------------------------------------------------------------------
// HTTP helper
// ---------------------------------------------------------------------------

function httpPost(pathname, body) {
  return new Promise((resolve) => {
    const payload = JSON.stringify(body);
    const req = http.request({
      hostname: '127.0.0.1',
      port    : Number(UKAR_PORT),
      path    : pathname,
      method  : 'POST',
      headers : {
        'Content-Type'   : 'application/json',
        'Content-Length' : Buffer.byteLength(payload),
        'X-Ukar-Workspace': WORKSPACE_ID,
      },
      timeout: 10_000,
    }, (res) => {
      let data = '';
      res.setEncoding('utf8');
      res.on('data', chunk => { data += chunk; });
      res.on('end', () => {
        try { resolve(JSON.parse(data)); }
        catch { resolve(null); }
      });
    });
    req.on('error',   () => resolve(null));
    req.on('timeout', () => { req.destroy(); resolve(null); });
    req.write(payload);
    req.end();
  });
}

function sleep(ms) {
  return new Promise(r => setTimeout(r, ms));
}

function log(msg) {
  process.stdout.write(`[ukar-analyze] ${msg}\n`);
}

main().catch(e => {
  process.stderr.write(`[ukar-analyze] fatal: ${e.message}\n`);
});
