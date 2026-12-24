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
  "1. Card gate: call kanban_next-step first; edit no file unless a card and cardtask are doing.",
  "2. Search before read: use domainmap_rag-search, then file_read-section; prefer typed UKAR tools.",
  "3. On-demand depth: read ukar://agents, ukar://playbooks/{type}, ukar://principles/{id}, ukar://output-policy.",
  "4. Evidence: label claims measured, inferred, or guess; only measured proves work done.",
  "5. Failures: after two consecutive failures, stop and test a new root premise before retrying.",
].join("\n");

/** Deterministic conservative token estimate (ceil(chars / 4)). */
export function estimateTokens(text: string): number {
  return Math.ceil(text.length / 4);
}
