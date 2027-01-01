#!/usr/bin/env node
/**
 * UKAR PreCompact hook — deterministic durable-knowledge flush before compaction.
 *
 * Rule #1 (Separation of Responsibilities): never sends mutable Kanban column status
 * to MANS. Only looks up the active doing card ID to scope durable notes, discarded
 * hypotheses, failure causes, and the timestamped pause checkpoint.
 * Rule #3: fail-open (always exits 0), zero LLM calls, bounded timeouts.
 */

import { readFileSync } from "node:fs";
import { createRequire } from "node:module";

const a2aClient = createRequire(import.meta.url)("./a2a-client.js");
const CORE = process.env.UKAR_CORE_URL || "http://127.0.0.1:6583";

function readPayload() {
  try {
    return JSON.parse(readFileSync("/dev/stdin", "utf8"));
  } catch {
    return {};
  }
}

function corePost(tool, body) {
  return a2aClient.postTool(tool, body, { base: CORE, forceTCP: true, maxTime: 2 });
}

function main() {
  const p = readPayload();
  const cwd = typeof p.cwd === "string" && p.cwd ? p.cwd : process.cwd();
  const sessionId = typeof p.session_id === "string" ? p.session_id : "";

  try {
    const ws = corePost("workspace.info", { directory: cwd });
    if (!ws || !ws.ID) process.exit(0);

    let cardId = "";
    const cardsResp = corePost("kanban.card-list", { status: "doing", workspace_id: ws.ID });
    if (cardsResp && Array.isArray(cardsResp.cards) && cardsResp.cards.length > 0) {
      cardId = String(cardsResp.cards[0].id || "");
    }

    // Never include mutable Kanban column status in the flush payload (Rule #1).
    corePost("episodic.precompact-flush", {
      workspace_id: ws.ID,
      session_id: sessionId,
      card_id: cardId,
    });
  } catch {
    /* fail-open: never block context compaction */
  }
  process.exit(0);
}

main();
