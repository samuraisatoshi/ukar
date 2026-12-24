#!/usr/bin/env node
/**
 * UKAR DomainMap Sync — PostToolUse hook for Claude Code (CD-343 / EP-055 W2)
 *
 * Fires after every Bash tool call. If the command contained 'git commit',
 * triggers in sequence:
 *   1. POST /tools/domainmap.analyze  — re-extracts the code graph
 *   2. POST /tools/domainmap.rag-index — re-indexes entities into RAG
 *
 * HTTP 429 (rate limit) is ignored — the 1-hour cooldown is expected.
 * Core unreachable → fail-open (no error surfaced to the user).
 *
 * Required env var:
 *   UKAR_WORKSPACE_ID — target workspace; skips silently if absent
 *
 * Optional env vars:
 *   UKAR_ADDR   — ukar-core host:port (default: 127.0.0.1:6583)
 *   REPO_ROOT  — repo root path (default: cwd)
 */

import { readFileSync } from "node:fs";

const UKAR_PORT = process.env.UKAR_ADDR?.split(":")[1] ?? "6583";
const UKAR_BASE = `http://127.0.0.1:${UKAR_PORT}`;
const WORKSPACE_ID = process.env.UKAR_WORKSPACE_ID ?? "";
const REPO_ROOT = process.env.REPO_ROOT ?? process.cwd();

async function post(path, body) {
  const res = await fetch(`${UKAR_BASE}${path}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return res.status;
}

async function main() {
  let payload;
  try {
    payload = JSON.parse(readFileSync("/dev/stdin", "utf8"));
  } catch {
    process.exit(0);
  }

  if (payload.tool_name !== "Bash") process.exit(0);

  const cmd = payload.tool_input?.command ?? "";
  if (!cmd.includes("git commit")) process.exit(0);
  if (!WORKSPACE_ID) process.exit(0);

  try {
    const s1 = await post("/tools/domainmap.analyze", {
      workspace_id: WORKSPACE_ID,
      root: REPO_ROOT,
    });
    if (s1 !== 200 && s1 !== 429) {
      process.stderr.write(`domainmap-sync: analyze returned ${s1}\n`);
    }

    const s2 = await post("/tools/domainmap.rag-index", {
      workspace_id: WORKSPACE_ID,
    });
    if (s2 !== 200 && s2 !== 429) {
      process.stderr.write(`domainmap-sync: rag-index returned ${s2}\n`);
    }
  } catch {
    // core unreachable — fail open
  }
}

main().catch(() => process.exit(0));
