# Kanban Entry and Exit Prompts (`ukar-frame` and `ukar-unslop`)

Ukar ships two lightweight SDLC prompts (`ukar-frame` and `ukar-unslop`) across all nine MCP profiles and six harnesses. They complement Ukar's deterministic control plane without adding bulky prose playbooks.

## Human Entry — `ukar-frame` (Pre-Grooming)

Run `ukar-frame` before you create or groom a Kanban card:

1. Restate user intent, domain vocabulary, and non-goals.
2. Search existing code and decisions with `workspace_kb-search`, `ontology_brief`, and `domainmap_rag-search`.
3. Identify affected bounded contexts, invariants, and whether a Spock spec is required.
4. Create the card via `kanban_card-create` and continue with `ukar-groom`.

## Human Exit — `ukar-unslop` (Pre-Review)

Run `ukar-unslop` before moving a card from `doing` to `review`:

1. Inspect the full diff and remove dead code, redundant comments, and speculative fallbacks.
2. Verify every touched Go file is at most `540` lines and passes `internal/archtest`.
3. Confirm every claim carries measured test or build proof and mark criteria via `kanban_card-criteria-meet`.
4. Move the card to `review` only after clean tests and continue with `ukar-review-gate`.
