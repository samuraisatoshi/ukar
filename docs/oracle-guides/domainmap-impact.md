---
title: "domainmap-impact - blast radius analysis and card context in Ukar"
domain: tools
tags: [domainmap, impact, cross-impact, card-context, dependents, blast-radius, dependency, ukar-code]
related_tools: [domainmap_impact, domainmap_cross-impact, domainmap_card-context, domainmap_dependents]
search_phrases:
  - how to analyze the blast radius of a change in the Ukar codebase
  - how to find what depends on a file or entity in Ukar
  - how to get impact context for a kanban card in the domain map
  - how to calculate cross-impact across multiple modified files
  - how to prepare context before implementing a feature
  - how to find consumers or dependents of an entity in Ukar
  - domainmap impact cross-impact card-context dependents blast radius
---

## domainmap-impact

These tools analyze impact on the `ukar-code` domain map.
`domainmap_impact`, `domainmap_cross-impact`, and `domainmap_card-context` work forward (what an entity depends on).
`domainmap_dependents` works in reverse (what depends on an entity).

- `domainmap_impact {workspace_id, fqn}` follows outgoing edges (`calls`, `implements`, `imports`, `embeds`, `references`) up to `max_depth` hops.
  Filter edges with `kinds`. It answers "what changes if I touch X", not "what breaks if X changes".
- `domainmap_cross-impact {workspace_id, fqn_a, fqn_b}` returns the intersection of two forward impact sets.
  It finds shared dependencies, not consumers of both entities.
- `domainmap_card-context {workspace_id, files}` filters entities whose `File` matches an exact path in `files`.
  It does not read cards, read scope docs, or compute impact. The caller resolves the file list first.
- `domainmap_dependents {workspace_id, fqn}` is the reverse counterpart of `domainmap_impact`.
  It follows incoming edges (`to_fqn=fqn`) up to `max_depth` hops.
  It answers "who breaks if I change X".
  Epic `EP-DOMAINMAP-IMPACT-INTEGRITY` (`CD-DOMAINMAP-REVERSE-IMPACT`) adds this tool after a real demo-web case.
  Before this tool, renaming `useApiError` required manual grep to list consuming components.

## domainmap-impact-parameters

- `domainmap_impact`:
  - `workspace_id` and `fqn` (required).
  - `kinds` (optional): Array of relation types (`calls`, `implements`, `imports`, `embeds`, `references`). Omit it to include all types.
  - `max_depth` (optional): Default is 10.
  - Returns `{impacted: [...fqns]}`: Sorted, deduplicated FQNs reachable via outgoing edges (`from_fqn=fqn`).
- `domainmap_cross-impact`:
  - `workspace_id`, `fqn_a`, and `fqn_b` (required). Accepts exactly two FQNs, not an array.
  - `kinds` and `max_depth` (optional): Same behavior as `domainmap_impact`.
  - Returns `{impacted: []}`: The intersection of both forward impact sets, never a union or numeric score.
- `domainmap_card-context`:
  - `workspace_id` (required).
  - `files` (optional): Array of paths.
  - Returns `{count, items: [{fqn, kind, name}], vault_hits?}` for entities whose `File` matches `files` exactly.
- `domainmap_dependents`:
  - Same inputs as `domainmap_impact`: `workspace_id` and `fqn` (required), `kinds` and `max_depth` (optional, default 10).
  - Returns `{dependents: [...fqns]}`: FQNs reachable via incoming edges (`to_fqn=fqn`).

## domainmap-impact-example

```
# Forward impact: what entities in internal/domain/kanban/card.go depend on
domainmap_impact workspace_id="UKAR" fqn="ukar-core/internal/domain/kanban.Card"
# Returns: {impacted:["ukar-core/internal/domain/kanban.CardStatus","ukar-core/internal/domain/kanban.Sprint", ...]}

# Limit relation kind and traversal depth
domainmap_impact workspace_id="UKAR" fqn="ukar-core/internal/app/kanban.CardService" kinds=["calls"] max_depth=2

# Shared forward dependencies of two entities (not "who depends on both")
domainmap_cross-impact workspace_id="UKAR" fqn_a="ukar-core/internal/app/kanban.CardService" fqn_b="ukar-core/internal/app/kanban.SprintService"
# Returns: {impacted:[...]} - intersection of both forward sets, not union

# Filter entities by exact list of modified files (caller resolves the list)
domainmap_card-context workspace_id="UKAR" files=["internal/domain/kanban/card.go","internal/domain/kanban/sprint.go"]
# Returns: {count:12, items:[{fqn:"ukar-core/internal/domain/kanban.Card", kind:"struct", name:"Card"}, ...]}

# Reverse traversal: who consumes or depends on a symbol (incoming edges)
domainmap_dependents workspace_id="UKAR" fqn="ukar-core/internal/domain/kanban.ErrSprintFrozen"
# Returns: {dependents:["ukar-core/internal/app/kanban.CardService.checkSprintFreeze", ...]}
# checkSprintFreeze returns the sentinel; dependents points to callers of fqn, not targets of fqn
```

## domainmap-impact-errors

- Missing `workspace_id` or `fqn` on `domainmap_impact`: HTTP 400 `"workspace_id and fqn are required"`.
- Missing `workspace_id`, `fqn_a`, or `fqn_b` on `domainmap_cross-impact`: HTTP 400 `"workspace_id, fqn_a and fqn_b are required"`.
- Missing `workspace_id` or `fqn` on `domainmap_dependents`: HTTP 400 `"workspace_id and fqn are required"`.
- Unknown `fqn` on `domainmap_impact`, `domainmap_cross-impact`, or `domainmap_dependents`: Not an error. The tool finds no edges and returns an empty list.
- Missing `workspace_id` on `domainmap_card-context`: HTTP 400 `"workspace_id is required"`. Empty or omitted `files` is not an error.
- High `max_depth` has no timeout. The recursive Postgres CTE scales with graph density. Use small values on dense graphs.

## domainmap-impact-antipatterns

- Do not use `domainmap_impact` or `domainmap_cross-impact` to ask who depends on X. Both traverse forward; use `domainmap_dependents` for reverse impact.
- Do not treat `domainmap_cross-impact` output as a union. It returns an intersection; for a union, call `domainmap_impact` twice and merge client-side.
- `domainmap_cross-impact` has no reverse equivalent. To find consumers of both A and B, call `domainmap_dependents` twice and intersect client-side.
- Do not expect `domainmap_card-context` to map a `card_id` automatically. It does not read cards or scope docs; resolve the file list first.
- Do not replace `domainmap_query` with `domainmap_impact` or `domainmap_dependents`. `domainmap_query` runs semantic search on embeddings, while impact tools traverse graph relations.
