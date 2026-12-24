#!/usr/bin/env node
/**
 * pre-push-card-gate.mjs — Require an active UKAR card or matching HEAD card ID
 * before allowing git push into a registered workspace (CD-WSBND-02).
 */

import { execFileSync } from "node:child_process";
import { realpathSync } from "node:fs";
import { resolve as resolvePath } from "node:path";
import { fileURLToPath } from "node:url";

const DEFAULT_UKAR_BASE = `http://127.0.0.1:${process.env.UKAR_ADDR?.split(":")[1] ?? "6583"}`;
const CARD_ID_RE = /\bCD-[A-Z0-9-]+\b/g;
const ALLOWED_NAMED_STATUSES = new Set(["doing", "review", "tested", "done"]);
const EXEMPT_SUBJECT_RE = /^(?:revert\(|Revert "|release\()/;

function defaultFetchJson(url, body) {
  return fetch(url, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(2000),
  }).then(async (res) => {
    if (!res.ok) {
      const err = new Error(`HTTP ${res.status}`);
      err.status = res.status;
      throw err;
    }
    return res.json();
  });
}

/**
 * Pure decision helper for pre-push active-card ownership checks.
 * Returns { allowed: boolean, reason: string, note?: string }.
 */
export async function evaluatePrePushCardGate({
  root,
  commitSubject = "",
  ukarBase = DEFAULT_UKAR_BASE,
  fetchJson = defaultFetchJson,
  skipEnv = process.env.UKAR_SKIP_CARD_GATE,
} = {}) {
  if (skipEnv === "1") {
    return { allowed: true, reason: "override", note: "[pre-push-card-gate] skipped via UKAR_SKIP_CARD_GATE=1" };
  }
  if (EXEMPT_SUBJECT_RE.test((commitSubject || "").trim())) {
    return { allowed: true, reason: "exempt_subject" };
  }

  let resolved;
  try {
    resolved = await fetchJson(`${ukarBase}/tools/workspace.resolve-path`, { path: root });
  } catch {
    return { allowed: true, reason: "daemon_offline", note: "[pre-push-card-gate] ukar-core unreachable; skipping card gate" };
  }

  const wsId = resolved?.workspace?.ID;
  if (!wsId || resolved?.disambiguation_required) {
    return { allowed: true, reason: "unregistered_repo", note: "[pre-push-card-gate] repo not registered in ukar-core; skipping card gate" };
  }

  for (const status of ["doing", "review"]) {
    try {
      const resp = await fetchJson(`${ukarBase}/tools/kanban.card-list`, { status, workspace_id: wsId });
      const cards = Array.isArray(resp?.cards) ? resp.cards : (Array.isArray(resp) ? resp : []);
      if (cards.length > 0) {
        return { allowed: true, reason: `active_${status}_card`, workspaceId: wsId };
      }
    } catch {
      /* continue to explicit card check */
    }
  }

  const cardIds = [...new Set((commitSubject || "").match(CARD_ID_RE) ?? [])];
  for (const id of cardIds) {
    try {
      const card = await fetchJson(`${ukarBase}/tools/kanban.card-get`, { id, workspace_id: wsId });
      const status = String(card?.status ?? card?.Status ?? "").toLowerCase();
      if (card && ALLOWED_NAMED_STATUSES.has(status)) {
        return { allowed: true, reason: "head_card_ref", workspaceId: wsId, cardId: id };
      }
    } catch {
      /* card missing or belongs to another workspace */
    }
  }

  return {
    allowed: false,
    reason: "no_active_card",
    workspaceId: wsId,
    note:
      `[pre-push-card-gate] BLOCKED: workspace "${wsId}" has no active card (doing/review) ` +
      `and HEAD does not reference a valid card in "${wsId}". ` +
      `Move a card to doing in "${wsId}" before pushing (override: UKAR_SKIP_CARD_GATE=1).`,
  };
}

function parseRootArg(argv) {
  for (let i = 0; i < argv.length; i++) {
    if (argv[i] === "--root" && argv[i + 1]) return argv[i + 1];
    if (argv[i].startsWith("--root=")) return argv[i].slice("--root=".length);
  }
  return process.cwd();
}

async function main() {
  const root = realpathSync(resolvePath(parseRootArg(process.argv.slice(2))));
  let commitSubject = "";
  try {
    commitSubject = execFileSync("git", ["-C", root, "log", "-1", "--format=%s"], {
      stdio: "pipe",
      encoding: "utf8",
      timeout: 2000,
    }).trim();
  } catch {
    commitSubject = "";
  }
  const res = await evaluatePrePushCardGate({ root, commitSubject });
  if (res.note) {
    process.stderr.write(res.note + "\n");
  }
  process.exit(res.allowed ? 0 : 1);
}

const isMain = process.argv[1] && resolvePath(process.argv[1]) === fileURLToPath(import.meta.url);
if (isMain) {
  main();
}
