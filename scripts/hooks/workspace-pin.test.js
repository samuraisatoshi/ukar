'use strict';
// workspace-pin.test.js (CD-WORKSPACE-GLOBAL-PIN)
// No hook, start script or MCP source may fall back to a fixed workspace. The
// workspace comes from UKAR_WORKSPACE_ID, else from the start folder; with
// neither, the work is skipped or refused, never sent to another workspace.

const test = require('node:test');
const assert = require('node:assert');
const http = require('node:http');
const os = require('node:os');
const fs = require('node:fs');
const path = require('node:path');
const { spawn } = require('node:child_process');

const ROOT = path.resolve(__dirname, '..', '..');

// UKAR_WORKSPACE_ID followed by ||, ?? or :- and a non-empty literal.
const LITERAL_FALLBACK = /UKAR_WORKSPACE_ID["' )\]]*(\|\||\?\?|:-)\s*["']?[A-Za-z0-9_]/;

function sources() {
  const out = [];
  const add = (dir, ext) => {
    const abs = path.join(ROOT, dir);
    if (!fs.existsSync(abs)) return;
    for (const f of fs.readdirSync(abs)) {
      if (f.endsWith(ext) && !f.includes('.test.')) out.push(path.join(dir, f));
    }
  };
  add('scripts/hooks', '.js');
  add('scripts/lib', '.js');
  add('ukar-mcp/src', '.ts');
  add('.opencode/plugins', '.ts');
  out.push('scripts/start-ukar.sh', 'dev/run.sh', 'scripts/ukar-exec-sandbox.sh');
  return out.filter((f) => fs.existsSync(path.join(ROOT, f)));
}

test('no hook, start script or MCP source falls back to a fixed workspace', () => {
  const hits = [];
  for (const rel of sources()) {
    const lines = fs.readFileSync(path.join(ROOT, rel), 'utf8').split('\n');
    lines.forEach((line, i) => {
      if (/^\s*(#|\/\/|\*)/.test(line) || /^\s*echo /.test(line)) return;
      if (LITERAL_FALLBACK.test(line)) hits.push(`${rel}:${i + 1}: ${line.trim()}`);
    });
  }
  assert.deepStrictEqual(hits, [], `fixed workspace fallback found:\n${hits.join('\n')}`);
});

function fakeCore() {
  const calls = [];
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (c) => { body += c; });
    req.on('end', () => {
      calls.push(req.url);
      res.writeHead(200, { 'Content-Type': 'application/json' });
      // workspace.info finds no workspace for the folder.
      res.end(req.url.endsWith('/tools/workspace.info') ? '{}' : '{"job_id":"j","status":"done"}');
    });
  });
  return new Promise((resolve) => server.listen(0, '127.0.0.1', () => resolve({ server, calls })));
}

test('async-analyze sends no work when the repo folder has no workspace', async () => {
  const { server, calls } = await fakeCore();
  const port = server.address().port;
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'ws-pin-'));
  const env = { ...process.env, HOME: home, UKAR_ADDR: `127.0.0.1:${port}` };
  delete env.UKAR_WORKSPACE_ID;
  try {
    const code = await new Promise((resolve) => {
      const p = spawn(process.execPath, [path.join(__dirname, 'async-analyze.js'), home], { env, stdio: 'ignore' });
      p.on('exit', resolve);
    });
    assert.strictEqual(code, 0);
    assert.ok(calls.some((u) => u.endsWith('/tools/workspace.info')), `calls: ${calls}`);
    assert.ok(!calls.some((u) => u.includes('domainmap.')), `analyze sent with no workspace: ${calls}`);
  } finally {
    server.close();
    fs.rmSync(home, { recursive: true, force: true });
  }
});

// CD-CORE-WORKSPACE-FAIL-CLOSED: ukar-core and ukar-mcp must agree on the exact free-tool list.
function quotedNames(rel, start, end) {
  const text = fs.readFileSync(path.join(ROOT, rel), 'utf8');
  const block = text.slice(text.indexOf(start), text.indexOf(end, text.indexOf(start)));
  return [...block.matchAll(/"([a-z][a-z0-9._-]*)"/g)].map((m) => m[1]).sort();
}

test('the Go and TS workspace-free tool lists are equal and exact', () => {
  const goList = quotedNames('internal/infra/httpapi/workspace_free_tools.go', 'var workspaceFreeTools', '\n}\n');
  const tsList = quotedNames('ukar-mcp/src/workspaceGuard.ts', 'WORKSPACE_FREE_TOOLS', ']);');
  assert.ok(goList.length > 20, `Go list too short: ${goList.length}`);
  assert.deepStrictEqual(tsList, goList);
  for (const n of goList) assert.ok(!n.endsWith('.') && !n.includes('*'), `${n} is a prefix, not a tool name`);
  assert.ok(!goList.includes('workspace.kb-add'), 'workspace.kb-add must need a workspace');
});
