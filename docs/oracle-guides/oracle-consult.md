title: "oracle-consult - deterministic \"what should I do now?\" wizard orchestrating oracle-search, tool-advisor, kb/tip, and kanban next-step"
namespace: oracle
domain: tools
tags: [oracle, consult, wizard, orchestration, tool-advisor, kb, tip, kanban, lifecycle, next-step, briefing, miss-telemetry]
related_tools: [oracle.consult, rag.oracle-search, tool-advisor, workspace_kb-search, workspace_tip-search, kanban_next-step, oracle.gaps-report]
search_phrases:
  - I am lost and do not know which tool to use for this task
  - what is the next action for this intent
  - wizard that decides what to do next from a free-text question
  - how to track vault reindex what to do now
  - my card does not move to doing what should I do
  - difference between oracle.consult and rag.oracle-search
  - oracle consult returned covered false what does it mean
  - operational briefing with next action rationale common errors alternatives sources

## oracle-consult

`oracle.consult` is the deterministic "what should a lost agent do now?" wizard (`CD-ORACLE-CONSULT-WIZARD`, `CT-CONSULT-1,2,3`). Given a free-text intent, it returns one dense operational briefing. It orchestrates existing retrieval services (`rag.oracle-search`, `tool-advisor`, workspace KB/tip search, and `kanban_next-step`) with zero LLM inference.

Pipeline steps:
1. Run `rag.oracle-search` with `k=10`. If the top score meets or exceeds `threshold` (default `0.45`, same as `oracle_misses`), the oracle covers the intent.
2. If the oracle does not cover the intent, run `tool-advisor` as fallback (`k=8`). If its top score crosses `threshold`, mark it covered.
3. If neither covers the intent, record a miss with the existing `MissRecorder` from `rag.oracle-search` (`CD-ORACLE-MISS-TELEMETRY`). It creates no second telemetry instance and returns the honest not-covered shape.
4. When covered (by oracle or `tool-advisor`), run a second `tool-advisor` lookup to add alternatives and sources. It excludes already-listed tools.
5. If `workspace_id` is set, add matches from `workspace_kb-search` and `workspace_tip-search`.
6. If the intent mentions card, epic, or sprint plus a transition verb (move, lock, block, create, next step), enter the lifecycle branch. With a `CD-` or `EP-` ID and `kanban_next-step` available, call the real Action and overwrite `proxima_acao`, `racional`, and `fontes`. Without an ID, set `lifecycle.matched=true` pointing to the generic `kanban_next-step` contract and do not fabricate a card.

## oracle-consult-parameters

Endpoint: `POST /tools/oracle.consult {intent: string, workspace_id?: string}`.
- `intent` is mandatory. Empty or whitespace-only `intent` returns 400 `"intent is required"`.
- `workspace_id` is optional. It enables KB/tip enrichment only and does not affect the `covered` decision.

When `covered:true`, the response returns `{covered:true, proxima_acao:{tool, exemplo_params}, racional, erros_comuns[], alternativas[], fontes[], lifecycle?}`. Every field comes verbatim from retrieved chunks or entries, never invented.

When `covered:false`, the response returns only `{covered:false, misses_registrado: bool, sugestao:"fallback humano"}`. No other field appears. `misses_registrado` is `false` (not an error) when the deployment has no `MissRecorder` wired.

## oracle-consult-example

```
# fixture 1: intent with a strong match in oracle-search
curl -X POST http://127.0.0.1:6583/tools/oracle.consult -d '{"intent":"how to track vault reindex"}'
# -> {
#   "covered": true,
#   "proxima_acao": {"tool": "rag_vault-reindex-status", "exemplo_params": {"example": "rag_vault-reindex-status job_id=..."}},
#   "racional": "rag_vault-reindex-status (doc_id=vault-reindex#0, score=0.91): ...",
#   "erros_comuns": ["job_id unknown -> 404 ..."],
#   "fontes": ["oracle:vault-reindex#0#overview", "oracle:vault-reindex#2#example", ...]
# }

# fixture 2: lifecycle intent WITHOUT a CD-/EP- ID -> points to the generic contract
curl -X POST http://127.0.0.1:6583/tools/oracle.consult -d '{"intent":"my card does not move to doing"}'
# -> {
#   "covered": true,
#   "proxima_acao": {"tool": "kanban_next-step", "exemplo_params": {"card_id": "<CD-XXX or EP-XXX detected in intent>"}},
#   "lifecycle": {"matched": true}
#   # no card_id and no action: no CD-/EP- ID appeared in the text,
#   # so oracle.consult never called kanban_next-step
# }

# fixture 2 variant WITH an ID -> real Action overwrites proxima_acao and racional
curl -X POST http://127.0.0.1:6583/tools/oracle.consult -d '{"intent":"card CD-777 does not move to doing"}'
# -> {"lifecycle": {"matched": true, "card_id": "CD-777", "action": {...}},
#     "proxima_acao": {"tool": "kanban_card-move", "exemplo_params": {"card_id": "CD-777"}}}

# fixture 3: intent with no match -> honest not-covered response
curl -X POST http://127.0.0.1:6583/tools/oracle.consult -d '{"intent":"completely random question unrelated to ukar"}'
# -> {"covered": false, "misses_registrado": true, "sugestao": "fallback humano"}
```

## oracle-consult-errors

- Real `rag.oracle-search` failure (Postgres or embedding down, timeout) -> 500 with the original error. This differs from `covered:false`, which is a valid "nothing strong found" result.
- Empty or whitespace-only `intent` -> 400 `"intent is required"`.
- Errors from `tool-advisor`, `workspace_kb-search`, `workspace_tip-search`, or `kanban_next-step` do not fail the request. Enrichment and lifecycle run best-effort; only `rag.oracle-search` failure is fatal.

## oracle-consult-antipatterns

- Do not treat `covered:false` as an error for automatic retries. Repeating the same `intent` returns the same result. Rephrase the question or escalate to a human (`sugestao:"fallback humano"`).
- Do not expect `proxima_acao`, `racional`, or `fontes` when `covered:false`. The endpoint omits them by design.
- Do not assume `lifecycle.matched:true` means the wizard queried a card. Check `lifecycle.card_id`. If empty, no `CD-`/`EP-` ID existed and `kanban_next-step` never ran. A real Action exists only when `lifecycle.action` is non-null.
- Do not pass `workspace_id` expecting it to change `covered`, `proxima_acao`, or `racional`. It adds only KB/tip alternatives and sources.
- Do not call `oracle.consult` in a tight loop to test a newly written guide. New or edited guides enter the index only after `oracle.reindex`. Boot auto-index runs once when the namespace is empty.
