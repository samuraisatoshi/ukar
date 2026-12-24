#!/usr/bin/env node
/**
 * UKAR RAG Sync — PostToolUse hook for Claude Code
 *
 * Fires after every Bash tool call. When the command was a git commit:
 * 1. Discovers files touched in that commit.
 * 2. For Go files: calls domainmap.analyze to extract topological metadata.
 * 3. Re-indexes via POST /tools/rag.index (chunks mode with topology, or
 *    documents mode as fallback) so the vector store stays current.
 *
 * Reads stdin: { tool_name, tool_input, tool_response, ... }
 * Exits 0 always (non-blocking; index failures are logged to stderr).
 */

import { readFileSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { createRequire } from "node:module";
import { resolveWorkspaceSync } from "../lib/ukar-workspace-resolver.js";

const a2aClient = createRequire(import.meta.url)("./a2a-client.js");

const UKAR_URL = process.env.UKAR_URL ?? "http://127.0.0.1:6583";
const INDEXED_EXTENSIONS = new Set([
  ".go", ".ts", ".tsx", ".js", ".mjs", ".cjs",
  ".py", ".cs", ".java", ".kt", ".rs", ".rb", ".php", ".swift",
  ".md", ".yaml", ".yml", ".toml",
]);

let WORKSPACE_ID = ""; // resolved in main() from the folder; ukar-core refuses a scoped call without it

/** POST to ukar-core through the shared client (no shell), scoped to WORKSPACE_ID. Null on failure. */
function corePost(tool, body, maxTime) {
  return a2aClient.postTool(tool, body, { base: UKAR_URL, forceTCP: true, maxTime, workspace: WORKSPACE_ID });
}

/** Run git with an argv array (no shell) and return the listed names, or null. */
function gitNames(args) {
  try {
    const out = execFileSync("git", args, { stdio: "pipe", encoding: "utf8", timeout: 5000, windowsHide: true });
    return out.split(/\r?\n/).map((s) => s.trim()).filter(Boolean);
  } catch {
    return null;
  }
}

/** Call domainmap.analyze for a single file, return entities array or []. */
function analyzeDomainmap(relPath) {
  const result = corePost("domainmap.analyze", { path: relPath }, 10);
  return Array.isArray(result?.entities) ? result.entities : []; // [] → skip topology
}

/** Build a chunk from a domainmap entity + file text for one entity. */
function entityToChunk(relPath, text, entity) {
  return {
    id: `${relPath}#${entity.fqn ?? entity.name}`,
    doc_id: relPath,
    index: 0,
    text,
    entity_fqn: entity.fqn ?? entity.name ?? "",
    kind: entity.kind ?? "",
    bounded_context: entity.bounded_context ?? entity.boundedContext ?? "",
    calls: Array.isArray(entity.calls) ? entity.calls : [],
    called_by: Array.isArray(entity.called_by ?? entity.calledBy) ? (entity.called_by ?? entity.calledBy) : [],
  };
}

function main() {
  let payload;
  try {
    const raw = readFileSync(0, "utf8"); // fd 0: /dev/stdin does not exist on Windows
    payload = JSON.parse(raw);
  } catch {
    process.exit(0);
  }

  if (payload?.tool_name !== "Bash") process.exit(0);

  const cmd = payload?.tool_input?.command ?? "";
  if (!/\bgit\s+commit\b/.test(cmd)) process.exit(0);

  // Collect files changed in the latest commit. git runs with no shell, so the
  // fallback is in code, not a POSIX "2>/dev/null ||" chain.
  const changedFiles = gitNames(["diff", "HEAD~1", "--name-only"]) ?? gitNames(["diff", "--cached", "--name-only"]);
  if (!changedFiles) process.exit(0);

  const indexed = changedFiles.filter((f) => {
    const dot = f.lastIndexOf(".");
    return dot !== -1 && INDEXED_EXTENSIONS.has(f.slice(dot));
  });

  if (indexed.length === 0) process.exit(0);

  // CD-CORE-WORKSPACE-FAIL-CLOSED: index into the workspace of this folder; outside a workspace, skip.
  WORKSPACE_ID = resolveWorkspaceSync(process.cwd());
  if (!WORKSPACE_ID) {
    process.stderr.write(`[rag-sync] no registered workspace for ${process.cwd()} — skipping\n`);
    process.exit(0);
  }

  // For each file: try domainmap enrichment (Go files), fall back to raw doc.
  const chunks = [];
  const documents = [];

  for (const relPath of indexed) {
    let text;
    try {
      text = readFileSync(relPath, "utf8");
    } catch {
      continue; // file deleted — skip
    }

    if (relPath.endsWith(".go")) {
      const entities = analyzeDomainmap(relPath);
      if (entities.length > 0) {
        for (const entity of entities) {
          chunks.push(entityToChunk(relPath, text, entity));
        }
        process.stderr.write(`[rag-sync] ${relPath}: ${entities.length} entities enriched\n`);
        continue;
      }
    }

    // No domainmap data — index as plain document.
    documents.push({
      id: relPath,
      text,
      metadata: { source: relPath, event: "git-commit" },
    });
  }

  let indexed_count = 0;

  // Index enriched chunks (topology mode).
  if (chunks.length > 0) {
    if (corePost("rag.index", { chunks }, 30)) indexed_count += chunks.length;
    else process.stderr.write("[rag-sync] chunk index failed: ukar-core offline or HTTP error\n");
  }

  // Index plain documents (fallback mode).
  if (documents.length > 0) {
    if (corePost("rag.index", { documents }, 30)) indexed_count += documents.length;
    else process.stderr.write("[rag-sync] document index failed: ukar-core offline or HTTP error\n");
  }

  if (indexed_count > 0) {
    process.stderr.write(`[rag-sync] indexed ${indexed_count} item(s) after commit (${chunks.length} with topology, ${documents.length} plain)\n`);
  }

  process.exit(0);
}

main();
