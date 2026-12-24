title: "vault-ssot-policy: Postgres board is the source of truth; Obsidian vault stores narrative only"
namespace: oracle
domain: governance
tags: [vault, kanban, ssot, governance, obsidian, scope-doc, taxonomy, dedup, card, epic]
related_tools: [kanban_card-scope-doc, vault_create-document, vault_compress-folder, kanban_card-criteria-add, workspace_kb-search, kanban_card-update]
search_phrases:
  - what is the source of truth between the kanban card and the obsidian vault doc
  - when to create a scope doc for a card or epic in the vault
  - status checkboxes in vault docs are an antipattern
  - vault ssot folder taxonomy scope-docs architecture kb deploy formal-specs reference
  - card doc duplicating criteria or status that exists on the kanban board
  - vault ssot policy postgres board source of truth versus narrative vault

## vault-ssot-policy

The Postgres kanban board is the single source of truth for control and governance. The Obsidian vault stores narrative detail only. This policy applies to all Ukar workspaces (`EP-VAULT-KANBAN-SSOT`).

Status, acceptance criteria, to-do items, gates, and atomic card tasks live only in Postgres. The vault stores problem context, decisions, risks, and design notes that do not fit in the card `description`. A vault document is never a progress dashboard. It records reasoning that Postgres does not model.

Measurements in the Ukar vault motivated this policy:
- The vault contains 1125 docs in `12-Scope-Docs`.
- Six folders duplicate the same doc class: `12-Scope-Docs`, `11-Scope-Docs`, `scope-docs`, `cards`, `15-Cards`, and `02-Cards`.
- Card and epic docs contain 611 checkbox lines (`- [ ]` or `- [x]`) that duplicate Postgres tables (`kb_criteria`, `card_tasks`, `ctx_todos`).
- Other workspaces repeat this pattern, such as the acme-api vault with more than 128 checkboxes.

## vault-ssot-policy-parameters

Skip a scope doc when a complete `description` and 2 or more `criteria` already cover the card. Most trivial and medium cards do not need a scope doc. Create a scope doc only for real complexity, such as multi-package design, architectural trade-offs, or documented risks. Do not create a scope doc by habit from the grooming gate.

Explicit prohibitions apply to every workspace:
1. Do not add status checkboxes (`- [ ]` or `- [x]`) to card or epic docs. Track status with `kanban_card-update` or `cardtask_move`.
2. Do not copy card `title`, `status`, `criteria`, or `description` into a vault doc. The card is the source of truth.
3. Do not create a doc when the card `description` already explains all work.
4. Do not track progress in markdown. Postgres tracks progress in `kb_criteria`, `card_tasks`, and `ctx_todos`.

Use this standard folder taxonomy for every workspace (one folder per doc class; `CD-VAULT-TAXONOMY-MIGRATION` tracks migration):
- `scope-docs/`: Card or epic docs that pass the complexity rule. Required frontmatter: `card:` or `epic:` (id), `problem:`, and `decision:`.
- `architecture/`: System design, ADRs, and component diagrams. Required frontmatter: `scope:` and `status: proposed|accepted|superseded`.
- `kb/`: Reusable domain knowledge with no link to a specific card.
- `deploy/`: Runbooks, deployment topology, and environment infrastructure decisions.
- `formal-specs/`: TLA+/TLC specifications and the rationale for SDD use.
- `reference/`: Stable platform facts such as naming, repository coordinates, and runtime decisions.

Do not keep a card or epic doc that fits none of these classes. Do not keep a doc whose content fits inside `description` and criteria.

## vault-ssot-policy-example

Before (violation in `scope-docs/CD-EXAMPLE-scope.md`, illustrative):
```markdown
### Progress
- [x] Implement POST /webhook endpoint
- [ ] Add HMAC signature validation
- [ ] Cover with integration test
```
Note: This example uses H3 because the oracle chunker splits on every line that starts with `## `, even inside a code fence.

This example duplicates state that Postgres already models. Drift starts when someone changes a vault checkbox without updating the card, or the reverse.

After (correct SSOT):
Add the 3 lines as card criteria with `kanban_card-criteria-add card_id="CD-EXAMPLE"`. Mark each criterion complete with `kanban_card-criteria-meet`. Read status with `kanban_card-get` or `kanban_card-brief`. No markdown needs synchronization.

Put real design reasoning in `scope-docs/CD-EXAMPLE-scope.md`, such as why the webhook uses HMAC instead of OAuth. Write narrative prose only. Omit checkboxes. Do not repeat the card `title` or `status`.

## vault-ssot-policy-errors

- Readers of `kanban_card-get` do not see status checkboxes inside vault docs. Governance reports incomplete or false status.
- Duplicated `description` or `criteria` text wastes RAG tokens during `workspace_kb-search` and `rag_oracle-search`.
- Drift between the board and the vault needs manual audit. No automatic process reconciles both stores.
- A doc with no real narrative value is a target for `vault_compress-folder` and deduplication. Compression deletes or shrinks it, which wastes your effort.

## vault-ssot-policy-antipatterns

- Do not put status checkboxes (`- [ ]` or `- [x]`) in any card or epic doc. Postgres always controls progress.
- Do not copy card `title`, `status`, `criteria`, or `description` into the doc body. Delete any doc that only repeats its card.
- Do not create a doc when the card `description` is sufficient. A complete description plus 2 or more criteria is the standard rule.
- Do not track progress in markdown with status tables, "Progress" sections, or check emojis. These fail the same rule as checkboxes.
- Do not create a scope doc by habit from the grooming gate. Evaluate real complexity first. `CD-GROOMING-GATE-SCOPE-OPTIONAL` makes this gate conditional later. Until then, the card author decides.
- See `CD-VAULT-DEDUP-TOOL` for deduplication across fragmented folders. See `CD-VAULT-COMPRESS-ASYNC` for async compression of low-signal docs.
