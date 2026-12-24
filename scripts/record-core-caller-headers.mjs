#!/usr/bin/env node
// Re-records cmd/ukar-core/testdata/caller_headers.json: the headers each in-repo caller of the core really sends.
// Run from the repo root after `npm run build` in ukar-mcp; needs go and bun. See vault 11-Domain-Reference/Loopback-API-Guard.md.
import http from 'node:http';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import { mkdtempSync, writeFileSync, existsSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const run = promisify(execFile);
const ROOT = resolve(fileURLToPath(new URL('..', import.meta.url)));
const OUT = resolve(ROOT, process.argv[2] ?? 'cmd/ukar-core/testdata/caller_headers.json');
const PORT = 6594; // recorder port; caller_replay_test.go maps it to the core's port
const BASE = `http://127.0.0.1:${PORT}`;
const MASKED = /secret|session-id|authorization|cookie|token/i; // identity headers are never committed

const rows = [];
let current = null;
const recorder = http.createServer((req, res) => {
  req.resume();
  req.on('end', () => {
    rows.push({ caller: current, method: req.method, path: req.url, headers: { ...req.headers } });
    res.setHeader('Content-Type', 'application/json');
    res.end('{}');
  });
});
await new Promise((ok) => recorder.listen(PORT, '127.0.0.1', ok));

async function step(name, fn) {
  current = name;
  try {
    await fn();
  } catch (err) {
    throw new Error(`recording "${name}" failed: ${String(err).slice(0, 300)}`);
  } finally {
    current = null;
  }
}

const mcpClient = join(ROOT, 'ukar-mcp/dist/coreClient.js');
if (!existsSync(mcpClient)) throw new Error('ukar-mcp is not built: run `npm run build` in ukar-mcp first');
const { CoreClient } = await import(pathToFileURL(mcpClient).href);
const hookLib = await import(pathToFileURL(join(ROOT, 'scripts/lib/ukar-kanban-gate.js')).href);

const cliDir = mkdtempSync(join(tmpdir(), 'ukar-cli-'));
const cli = join(cliDir, 'ukar-cli');
await run('go', ['build', '-mod=mod', '-o', cli, './cmd/ukar-cli'], { cwd: ROOT });
if (process.platform === 'darwin') await run('codesign', ['--force', '--sign', '-', cli]); // first exec of an unsigned binary hangs

const post = (extra) => ({ method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}', ...extra });
await step('node fetch (undici)', () => fetch(`${BASE}/tools/kanban.card-list`, post()));
await step('node http.request', () => new Promise((ok, fail) => {
  const req = http.request({ host: '127.0.0.1', port: PORT, path: '/tools/icg.gate-check', method: 'POST', headers: { 'Content-Type': 'application/json', 'Content-Length': 2 } }, (res) => { res.resume(); res.on('end', ok); });
  req.on('error', fail);
  req.end('{}');
}));
await step('node http.get', () => new Promise((ok, fail) => {
  http.get({ host: '127.0.0.1', port: PORT, path: '/a2a/stream' }, (res) => { res.resume(); res.on('end', ok); }).on('error', fail);
}));

const client = new CoreClient(BASE);
await step('ukar-mcp CoreClient.health', () => client.health());
await step('ukar-mcp CoreClient.callTool', () => client.callTool('kanban.card-list', {}));
await step('ukar-mcp CoreClient.callToolGet', () => client.callToolGet('workspace.list', {}));
await step('ukar-mcp CoreClient on its default http://localhost host name', () => new CoreClient(`http://localhost:${PORT}`).callTool('kanban.card-list', {}));

await step('hook lib ukar-workspace-resolver', () => hookLib.resolveWorkspaceId({ ukarBase: BASE, cwd: ROOT }));
await step('hook lib ukar-kanban-gate.checkGate', () => hookLib.checkGate({ ukarBase: BASE, workspaceId: 'UKAR' }));

await step('ukar-cli (Go net/http)', () => run(cli, ['tool', 'kanban.card-list', '--json', '{}'], { env: { UKAR_ADDR: `127.0.0.1:${PORT}`, PATH: '/usr/bin:/bin' }, timeout: 20000 }));
await step('bun fetch (OpenCode plugin runtime)', () => run('bun', ['-e', `await fetch("${BASE}/tools/agent.roster-announce", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" })`], { timeout: 20000 }));

recorder.close();
const calls = rows.filter((r) => r.caller);
for (const call of calls) {
  for (const name of Object.keys(call.headers)) if (MASKED.test(name)) call.headers[name] = '[MASKED]';
}
const bun = (await run('bun', ['--version'])).stdout.trim();
const note = 'Headers each in-repo caller sends to the core, recorded against a local recorder on port 6594 (the replay test maps it to the core port). Identity headers are masked; the guard never reads them. Re-record with scripts/record-core-caller-headers.mjs, never by hand.';
writeFileSync(OUT, JSON.stringify({ recordedWith: { node: process.version, bun, os: process.platform }, note, calls }, null, 2) + '\n');
console.log(`recorded ${calls.length} requests from ${new Set(calls.map((c) => c.caller)).size} callers into ${OUT}`);
process.exit(0);
