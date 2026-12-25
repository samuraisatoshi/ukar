---
name: ukar-frontdoor
description: Compact UKAR SDLC front-door. Run kanban_next-step first.
---
<!-- UKAR-MANAGED-FRONTDOOR-SKILL v1 -->
# UKAR Front-Door

1. Run `kanban_next-step` first; edit only with a card in `doing`.
2. Read `ukar://ukar-mode` and `ukar://playbooks/{type}` on demand.
3. Use `domainmap_rag-search` before `file_read-section`.
4. Pass `workspace_id` outside a workspace root.
5. Read `ukar://worker-contract`; do reversible in-scope work.
6. After compaction run `context.compact-resume`; log dead ends via `context.failed-attempt-record`.
7. Think -> plan -> validate first: use Spock (`formal-spec_*`) for algorithms/FSMs/concurrency.
8. Load `workspace_kb`/`workspace_tip` session-load and search them before non-trivial work.
