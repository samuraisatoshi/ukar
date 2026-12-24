#!/usr/bin/env node
// infra-reindex.js (CD-862)
// Called from post-commit.sh: reads infra file paths from stdin (one per line),
// indexes each file's content into RAG via POST /tools/rag.index.
// Non-blocking — exits 0 regardless of errors.

'use strict';

const http = require('http');
const fs   = require('fs');
const path = require('path');

const REPO_ROOT    = process.argv[2] || process.cwd();
const UKAR_PORT     = (process.env.UKAR_ADDR || '127.0.0.1:6583').replace(/^.*:/, '');

const RAG_URL      = `http://127.0.0.1:${UKAR_PORT}/tools/rag.index`;
const MAX_BYTES    = 32768; // 32 KB cap per file

async function main() {
  let stdin = '';
  process.stdin.setEncoding('utf8');
  for await (const chunk of process.stdin) stdin += chunk;

  const files = stdin.split('\n').map(l => l.trim()).filter(Boolean);
  if (files.length === 0) return;

  // CD-WORKSPACE-GLOBAL-PIN: env, else the workspace of the repo folder; none → skip.
  const { resolveWorkspaceSync } = await import('../lib/ukar-workspace-resolver.js');
  const WORKSPACE_ID = resolveWorkspaceSync(REPO_ROOT);
  if (!WORKSPACE_ID) {
    process.stderr.write(`[ukar-infra] no registered workspace for ${REPO_ROOT} — skipping\n`);
    return;
  }

  for (const relPath of files) {
    const absPath = path.join(REPO_ROOT, relPath);
    try {
      const stat = fs.statSync(absPath);
      if (!stat.isFile()) continue;
      const raw = fs.readFileSync(absPath);
      const text = raw.slice(0, MAX_BYTES).toString('utf8');
      if (!text.trim()) continue;

      // Stable doc ID derived from relative path.
      const docId = Buffer.from(relPath).toString('base64').replace(/[+/=]/g, '_').slice(0, 32);

      const body = JSON.stringify({
        documents: [{
          id: docId,
          source: relPath,
          text,
          metadata: { source: relPath, file_type: path.extname(relPath) || path.basename(relPath) },
        }],
      });

      await httpPost(RAG_URL, body, WORKSPACE_ID);
      process.stdout.write(`[ukar-infra] indexed ${relPath}\n`);
    } catch (e) {
      process.stderr.write(`[ukar-infra] skip ${relPath}: ${e.message}\n`);
    }
  }
}

function httpPost(url, body, workspaceId) {
  return new Promise((resolve) => {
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
      timeout: 5000,
    }, (res) => {
      res.resume(); // drain response
      res.on('end', resolve);
    });
    req.on('error',   resolve); // silent fail
    req.on('timeout', () => { req.destroy(); resolve(); });
    req.write(body);
    req.end();
  });
}

main().catch(() => {});
