---
name: ukar-frontdoor
description: Compact UKAR front-door. Run kanban_next-step first.
---
<!-- UKAR-MANAGED-FRONTDOOR-SKILL v1 -->
# UKAR Front-Door
1. Call `kanban_next-step`; edit only with a card `doing`.
2. Pass `workspace_id`; load `workspace_kb`/`tip` and search `domainmap_rag-search` before `file_read-section` or `doc_summarize`.
3. Plan/validate first: Spock `formal-spec_*` for algorithms/FSMs.
4. Read `ukar://ukar-mode`, `ukar://playbooks/{type}`, `ukar://worker-contract`.
5. After compaction: `context.compact-resume`; dead ends: `context.failed-attempt-record`.
