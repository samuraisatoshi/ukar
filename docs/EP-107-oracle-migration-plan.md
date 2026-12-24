# Oracle Guides Migration Plan — EP-107

The CD-1069 audit generated this plan. All 23 pre-EP-106 guides require migration to the vector-search-first schema.

## Summary

| Metric | Value |
|---|---|
| Total guides audited | 23 |
| Critical (missing `domain` + `search_phrases`) | 23 |
| High (canonical sections incomplete) | 0 |
| Medium (chunks oversized only) | 0 |
| OK | 0 |

Violation counts: `missing_domain`=23, `missing_search_phrases`=23, `chunk_too_large`=14 sections across 5 guides, `missing_title`=1.

## Batch W2 — Core Workflow (8 guides) — CD-1070

| Guide | Slugs | Violations | Status |
|---|---|---|---|
| card-lifecycle.md | 8 | missing_domain, missing_search_phrases | pending |
| cardtask.md | 9 | missing_domain, missing_search_phrases | pending |
| grooming.md | 7 | missing_domain, missing_search_phrases | pending |
| sprint.md | 9 | missing_domain, missing_search_phrases | pending |
| workspace.md | 12 | missing_domain, missing_search_phrases | pending |
| doing-gate.md | 6 | missing_domain, missing_search_phrases | pending |
| review-gate.md | 6 | missing_domain, missing_search_phrases, chunk_too_large | pending |
| handoff.md | 5 | missing_domain, missing_search_phrases, chunk_too_large (4 sections) | pending |

## Batch W3 — Platform/Infra/Knowledge (9 guides) — CD-1071

| Guide | Slugs | Violations | Status |
|---|---|---|---|
| domainmap-auto-analyze.md | 8 | missing_domain, missing_search_phrases | pending |
| iac-config.md | 5 | missing_domain, missing_search_phrases | pending |
| mcp-routing.md | 3 | missing_domain, missing_search_phrases | pending |
| rag-vault.md | 8 | missing_domain, missing_search_phrases, chunk_too_large | pending |
| output-policy.md | 6 | missing_domain, missing_search_phrases | pending |
| sidetask.md | 6 | missing_title, missing_domain, missing_search_phrases, chunk_too_large (5 sections, max 23 lines) | pending |
| kb-decision-capture.md | 5 | missing_domain, missing_search_phrases | pending |
| kb-when-to-capture.md | 6 | missing_domain, missing_search_phrases | pending |
| go-binary-service-registration.md | 6 | missing_domain, missing_search_phrases | pending |

## Batch W4 — Technical/Misc (6 guides) — CD-1072

| Guide | Slugs | Violations | Status |
|---|---|---|---|
| a2a-envelope.md | 6 | missing_domain, missing_search_phrases, chunk_too_large (2 sections) | pending |
| ukar-install-no-npm.md | 5 | missing_domain, missing_search_phrases | pending |
| errors-reference.md | 9 | missing_domain, missing_search_phrases | pending |
| memory-middleware-sse-guard.md | 5 | missing_domain, missing_search_phrases | pending |
| ollama-reasoning-for-json-extraction.md | 5 | missing_domain, missing_search_phrases | pending |
| single-instance-ukar-core.md | 4 | missing_domain, missing_search_phrases | pending |

## Migration Actions Per Guide

Complete these steps for each guide:

1. Add `title:` if missing (only `sidetask.md`).
2. Assign `domain:` by content type. Valid values: `tools` (MCP tools), `governance` (rules), `workflows` (processes), `patterns` (design), `errors` (error reference).
3. Add `search_phrases:` with at least 3 natural-language queries.
4. Rewrite oversized sections to 6 content lines or fewer.
5. For `domain=tools` guides, add `-parameters`, `-example`, `-errors`, and `-antipatterns` sections for each tool slug.
