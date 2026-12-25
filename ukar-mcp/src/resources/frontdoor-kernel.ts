/**
 * Compact MCP front-door initialization instructions (CD-SWARM-04).
 *
 * Sent via InitializeResult.instructions so every MCP harness receives the
 * same SDLC entry kernel without local plugin files.
 * Invariant: INV-FRONTDOOR-CARD-GATE (token budget <= 150).
 */

export const FRONTDOOR_MAX_TOKENS = 150;

export const FRONTDOOR_INSTRUCTIONS = [
  "UKAR SDLC Front Door (STE100):",
  "1. Gate: call kanban_next-step first; edit only with a card+cardtask doing.",
  "2. Context: load workspace_kb/tip-session-load; search domainmap_rag-search, workspace_kb/tip-search, then file_read-section.",
  "3. Think->plan->validate first: use Spock formal-spec_* for algorithms, FSMs, or concurrency before coding.",
  "4. Depth: read ukar://agents, ukar://playbooks/{type}, ukar://principles/{id}, ukar://output-policy.",
  "5. Evidence: tag claims measured, inferred, or guess; only measured proves done.",
  "6. Failures: after two consecutive failures, test a new premise.",
].join("\n");

/** Deterministic conservative token estimate (ceil(chars / 4)). */
export function estimateTokens(text: string): number {
  return Math.ceil(text.length / 4);
}
