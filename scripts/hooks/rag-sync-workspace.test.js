'use strict';
// rag-sync-workspace.test.js (CD-CORE-WORKSPACE-FAIL-CLOSED): rag-sync sends the workspace of its folder, or skips.

const test = require('node:test');
const assert = require('node:assert');
const http = require('node:http');
const os = require('node:os');
const fs = require('node:fs');
const path = require('node:path');
const { spawn, execFileSync } = require('node:child_process');

function fakeCore(info) {
  const calls = [];
  const server = http.createServer((req, res) => {
    req.on('data', () => {});
    req.on('end', () => {
      calls.push({ url: req.url, ws: req.headers['x-ukar-workspace'] || '' });
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(req.url.endsWith('/tools/workspace.info') ? JSON.stringify(info) : '{"entities":[]}');
    });
  });
  return new Promise((resolve) => server.listen(0, '127.0.0.1', () => resolve({ server, calls })));
}

// repoWithCommit makes a git repo whose last commit changes one indexed file.
function repoWithCommit() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rag-sync-ws-'));
  const git = (...a) => execFileSync('git', a, { cwd: dir, stdio: 'ignore' });
  git('init', '-q');
  git('-c', 'user.email=t@t', '-c', 'user.name=t', 'commit', '-q', '--allow-empty', '-m', 'base');
  fs.writeFileSync(path.join(dir, 'a.go'), 'package a\n');
  git('add', 'a.go');
  git('-c', 'user.email=t@t', '-c', 'user.name=t', 'commit', '-q', '-m', 'add a');
  return dir;
}

async function runHook(info) {
  const { server, calls } = await fakeCore(info);
  const port = server.address().port;
  const dir = repoWithCommit();
  const env = { ...process.env, UKAR_ADDR: `127.0.0.1:${port}`, UKAR_URL: `http://127.0.0.1:${port}` };
  delete env.UKAR_WORKSPACE_ID;
  try {
    const code = await new Promise((resolve) => {
      const p = spawn(process.execPath, [path.join(__dirname, 'rag-sync.js')], { cwd: dir, env, stdio: ['pipe', 'ignore', 'ignore'] });
      p.on('exit', resolve);
      p.stdin.end(JSON.stringify({ tool_name: 'Bash', tool_input: { command: 'git commit -m "add a"' } }));
    });
    return { code, calls };
  } finally {
    server.close();
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

test('rag-sync skips the index when its folder has no workspace', async () => {
  const { code, calls } = await runHook({});
  assert.strictEqual(code, 0);
  assert.ok(calls.some((c) => c.url.endsWith('/tools/workspace.info')), JSON.stringify(calls));
  assert.ok(!calls.some((c) => c.url.includes('rag.index') || c.url.includes('domainmap.')), JSON.stringify(calls));
});

test('rag-sync sends the resolved workspace header on each core call', async () => {
  const { code, calls } = await runHook({ ID: 'WS-T' });
  assert.strictEqual(code, 0);
  const scoped = calls.filter((c) => !c.url.endsWith('/tools/workspace.info'));
  assert.ok(scoped.length > 0, `no core call: ${JSON.stringify(calls)}`);
  for (const c of scoped) assert.strictEqual(c.ws, 'WS-T', `${c.url} sent workspace "${c.ws}"`);
});
