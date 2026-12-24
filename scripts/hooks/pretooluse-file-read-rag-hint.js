#!/usr/bin/env node
// pretooluse-file-read-rag-hint.js (CD-865)
// PreToolUse hook for mcp__ukar-code__file_read.
// Injects RAG indexing metadata hint — never blocks, exit 0 always.
// Claude decides autonomously whether to use file.query instead.

'use strict';

const http = require('http');
const fs   = require('fs');

async function main() {
  let raw = '';
  process.stdin.setEncoding('utf8');
  for await (const chunk of process.stdin) raw += chunk;

  let toolInput = {};
  try {
    const parsed = JSON.parse(raw);
    toolInput = parsed.tool_input || parsed.input || {};
  } catch { process.exit(0); }

  const filePath = toolInput.path || '';
  if (!filePath || filePath.includes('..')) process.exit(0);

  // CD-WORKSPACE-GLOBAL-PIN: env, else the workspace of the start folder; none → no hint.
  const { resolveWorkspaceSync } = await import('../lib/ukar-workspace-resolver.js');
  const workspaceId = resolveWorkspaceSync(process.cwd());
  if (!workspaceId) process.exit(0);

  // Count lines for context.
  let sizeLines = 0;
  try {
    const content = fs.readFileSync(filePath, 'utf8');
    sizeLines = content.split('\n').length;
  } catch { /* unreadable — still emit partial hint */ }

  // Check RAG indexing via rag.file-search (k=1, any query).
  try {
    const body = JSON.stringify({ path: filePath, query: '.', workspace_id: workspaceId, k: 1 });
    const result = await httpPost('http://127.0.0.1:6583/tools/rag.file-search', body, workspaceId);

    const indexed   = Array.isArray(result.chunks) && result.chunks.length > 0;
    const freshness = !indexed ? 'not-indexed' : result.stale ? 'stale' : 'fresh';
    const hint = indexed && !result.stale
      ? 'The file is indexed in RAG and fresh. Use file.query for focused questions instead of a full read.'
      : indexed
      ? 'The file is indexed in RAG but stale. Use file.read for current content.'
      : 'The file is not indexed in RAG. file.read is the only option.';

    const metadata = { indexed, freshness, size_lines: sizeLines, hint };
    process.stdout.write('[RAG hint] ' + JSON.stringify(metadata) + '\n');
  } catch {
    // Silent fail — network unavailable or server down; do not block.
  }

  process.exit(0);
}

function httpPost(url, body, workspaceId) {
  return new Promise((resolve, reject) => {
    const u = new URL(url);
    const req = http.request({
      hostname : u.hostname,
      port     : u.port || 80,
      path     : u.pathname,
      method   : 'POST',
      headers  : {
        'Content-Type'   : 'application/json',
        'Content-Length' : Buffer.byteLength(body),
        'X-Ukar-Workspace': workspaceId,
      },
      timeout: 2000,
    }, (res) => {
      let data = '';
      res.on('data', (d) => { data += d; });
      res.on('end', () => {
        try { resolve(JSON.parse(data)); }
        catch { reject(new Error('parse error')); }
      });
    });
    req.on('error',   reject);
    req.on('timeout', () => { req.destroy(); reject(new Error('timeout')); });
    req.write(body);
    req.end();
  });
}

main().catch(() => process.exit(0));
