/**
 * UKAR Kanban Gate Check — PreToolUse hook
 *
 * Fires before mcp__ukar-kanban__kanban_card-move.
 * Fetches current card status from ukar-core via HTTP and validates
 * the requested transition against the canonical FSM.
 * Blocks invalid transitions with a human-readable reason.
 *
 * Difference from Ukar original: no SQLite — uses HTTP GET to ukar-core.
 * Fails open (exit 0) if ukar-core is unavailable.
 *
 * Exit codes:
 *   0 → allow
 *   2 → block (message written to stdout)
 */

import { readFileSync } from "node:fs";

const UKAR_CORE_URL = process.env["UKAR_CORE_URL"] ?? "http://localhost:6583";

// Canonical FSM
const VALID_TRANSITIONS = new Map([
  ["backlog",   new Set(["grooming", "discarded"])],
  ["grooming",  new Set(["ready", "backlog", "discarded"])],
  ["ready",     new Set(["doing", "discarded"])],
  ["doing",     new Set(["review", "blocked", "discarded"])],
  ["blocked",   new Set(["doing", "backlog", "discarded"])],
  ["review",    new Set(["tested", "doing", "discarded"])],
  ["tested",    new Set(["done", "review", "discarded"])],
  ["done",      new Set([])],
  ["discarded", new Set([])],
]);

async function fetchCardStatus(cardId) {
  const res = await fetch(`${UKAR_CORE_URL}/tools/kanban.card-get`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ id: cardId }),
    signal: AbortSignal.timeout(3000),
  });
  if (!res.ok) return null;
  const data = await res.json();
  return typeof data?.Status === "string" ? data.Status.toLowerCase() : null;
}

async function main() {
  let payload;
  try {
    const raw = readFileSync("/dev/stdin", "utf8");
    payload = JSON.parse(raw);
  } catch {
    process.exit(0);
  }

  const toolName = typeof payload?.tool_name === "string" ? payload.tool_name : "";
  const args = payload?.tool_input ?? {};

  if (toolName !== "mcp__ukar-kanban__kanban_card-move") {
    process.exit(0);
  }

  const cardId = typeof args.id === "string" ? args.id.trim() : null;
  const targetStatus = typeof args.to === "string" ? args.to.trim().toLowerCase() : null;
  if (!cardId || !targetStatus) process.exit(0);

  let currentStatus;
  try {
    currentStatus = await fetchCardStatus(cardId);
  } catch {
    process.exit(0); // ukar-core unavailable — fail open
  }

  if (!currentStatus) process.exit(0); // unknown card — let MCP handle it

  const validTargets = VALID_TRANSITIONS.get(currentStatus);
  if (validTargets !== undefined && !validTargets.has(targetStatus)) {
    const allowed = [...validTargets].join(", ") || "(none — terminal state)";
    process.stdout.write(
      `GOVERNANCE VIOLATION:\n` +
      `[kanban.invalid-transition] Cannot move ${cardId} from '${currentStatus}' to '${targetStatus}'.\n` +
      `Valid transitions from '${currentStatus}': ${allowed}\n`,
    );
    process.exit(2);
  }

  process.exit(0);
}

main().catch(() => process.exit(0)); // fail open on any unexpected error
