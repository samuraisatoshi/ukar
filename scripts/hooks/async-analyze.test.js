'use strict';
// async-analyze.test.js (CD-DOMAINMAP-ASYNC-CAP-SKIP-SILENT)
// Runs the post-commit hook against a fake ukar-core and a throwaway HOME so the
// real debounce marker is never touched.

const test = require('node:test');
const assert = require('node:assert');
const http = require('node:http');
const os = require('node:os');
const fs = require('node:fs');
const path = require('node:path');
const { spawn } = require('node:child_process');

const SCRIPT = path.join(__dirname, 'async-analyze.js');

function startFakeCore(handler) {
  const calls = [];
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (c) => { body += c; });
    req.on('end', () => {
      calls.push(req.url);
      const out = handler(req.url);
      res.writeHead(out.status, { 'Content-Type': 'application/json', ...(out.headers || {}) });
      res.end(JSON.stringify(out.body));
    });
  });
  return new Promise((resolve) => {
    server.listen(0, '127.0.0.1', () => resolve({ server, calls, port: server.address().port }));
  });
}

function runHook(port, home) {
  return new Promise((resolve) => {
    const child = spawn(process.execPath, [SCRIPT, os.tmpdir()], {
      env: { ...process.env, HOME: home, UKAR_ADDR: `127.0.0.1:${port}`, UKAR_WORKSPACE_ID: 'TEST-CAPACITY' },
    });
    let out = '';
    child.stdout.on('data', (d) => { out += d; });
    child.on('close', (code) => resolve({ code, out }));
  });
}

test('capacity refusal (429, no job_id) is a silent best-effort skip: no polling, no rag-index, exit 0', async () => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'ukar-hook-'));
  const core = await startFakeCore((url) => (url === '/tools/domainmap.analyze-async'
    ? { status: 429, headers: { 'Retry-After': '30' }, body: { error: 'analysis capacity reached; retry later', workspace_id: 'TEST-CAPACITY', retry_after_seconds: 30 } }
    : { status: 500, body: { error: 'unexpected call' } }));
  try {
    const started = Date.now();
    const { code, out } = await runHook(core.port, home);
    assert.strictEqual(code, 0);
    assert.ok(/no job started/.test(out), out);
    assert.deepStrictEqual(core.calls, ['/tools/domainmap.analyze-async']);
    assert.ok(Date.now() - started < 5000, 'must not poll when no job was started');
  } finally {
    core.server.close();
    fs.rmSync(home, { recursive: true, force: true });
  }
});

test('a started job is polled and rag-index runs once it is done (no regression)', async () => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'ukar-hook-'));
  const core = await startFakeCore((url) => {
    if (url === '/tools/domainmap.analyze-async') return { status: 202, body: { workspace_id: 'TEST-CAPACITY', job_id: 'j1', status: 'started' } };
    if (url === '/tools/domainmap.analyze-status') return { status: 200, body: { job_id: 'j1', status: 'done', entity_count: 1, relation_count: 2 } };
    if (url === '/tools/domainmap.rag-index') return { status: 202, body: { job_id: 'r1', status: 'started' } };
    return { status: 500, body: { error: 'unexpected call' } };
  });
  try {
    const { code } = await runHook(core.port, home);
    assert.strictEqual(code, 0);
    assert.deepStrictEqual(core.calls, [
      '/tools/domainmap.analyze-async',
      '/tools/domainmap.analyze-status',
      '/tools/domainmap.rag-index',
    ]);
  } finally {
    core.server.close();
    fs.rmSync(home, { recursive: true, force: true });
  }
});
