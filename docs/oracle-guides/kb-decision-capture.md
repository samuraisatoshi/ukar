title: kb decision capture guide
namespace: oracle
tags: [kb, decision-capture, workspace-kb-add, kb-publish, kb-vs-vault, rag]
domain: governance
search_phrases:
  - kb decision capture workspace_kb-add publish draft problem solution failed_approaches
  - kb vs vault distinction KB problem solution RAG search lifecycle FSM
  - kb decision capture how to capture design decision architectural choice rationale


## kb-decision-capture
Do not store design decisions only in card fields with `kanban_card-update`.
Card `description` and `notes` fields do not enter the semantic RAG index.
Future sessions cannot find them and repeat the same search.
Store decisions in the Knowledge Base with `workspace_kb-add`. It creates a `KBEntry` in `draft` status.
After `workspace_kb-publish`, the tool indexes two RAG documents (`problem` and `solution`).
`workspace_kb-search` queries those documents. `workspace_kb-session-load` loads them.
The domain model uses `problem` and `solution` instead of title and content.
A `KBEntry` stores `problem`, `failed_approaches`, `solution`, `solution_context`, `rationale`, and `tags`.
Cards track progress (status, criteria, priority). The KB stores durable knowledge.
Never use `kanban_card-update` for knowledge that must survive the session.

## kb-decision-capture-how
Call `workspace_kb-add` with three required fields: `workspace_id`, `problem`, and `solution`.
A missing field returns 400 with `"workspace_id, problem, and solution are required"`.
Optional MCP fields are `failed_approaches` (array of `{description, reason}` objects), `solution_context`, `rationale`, and `tags` (array of strings).
The domain checks field lengths.
A `problem` over 2000 characters returns 422 `"kb: problem exceeds 2000 characters"`.
A `solution` over 3000 characters returns 422 `"kb: solution exceeds 3000 characters"`.
New entries start in `draft` status with default confidence `0.7`.
The response returns `{id, status}`. Save `id`. Publish, update, deprecate, get, and delete require `kb_id`.
Call `workspace_kb-publish kb_id="<id>"` to move from `draft` to `published`. It returns `{id, status, rag_docs_indexed: 2}`.
Call `workspace_kb-delete kb_id="<id>"` to delete the entry and its RAG documents.
Call `workspace_kb-deprecate kb_id="<id>"` to hide the entry from search and keep the record.

## when-to-use-kb-decision-capture
Use `workspace_kb-add` when you select one architecture or code option over alternatives.
Map the choice problem to `problem` and the selected design to `solution`.
Map the reason to `rationale`. Map rejected options and rejection reasons to `failed_approaches`.
Good examples:
- Require an approval area for auto-curation instead of direct portfolio writes.
- Use `gpt-oss` for structured JSON extraction.
- Replace slow `JSONB` `ORDER BY` queries over 50KB with IDs and lazy fetch.
- Use service-to-service dependency injection instead of self-MCP calls for oracle indexing.
Use `solution_context` to state when the decision applies and when it does not apply.
Create entries only when a non-obvious reason exists.
An entry without rationale or alternatives gives low value.

## errors-kb-decision-capture
The most common mistake is storing a decision with `kanban_card-update` instead of `workspace_kb-add`.
That keeps the knowledge out of the RAG index. Move that knowledge into a `KBEntry`.
Request errors:
- Missing required field -> 400 `"workspace_id, problem, and solution are required"`.
- `problem` over 2000 characters -> 422 `"kb: problem exceeds 2000 characters"`.
- `solution` over 3000 characters -> 422 `"kb: solution exceeds 3000 characters"`.
- Missing `kb_id` on publish, deprecate, get, update, or delete -> 400 `"kb_id is required"`.
- `workspace_kb-publish` on a non-`draft` entry -> 422 `"kb: invalid status transition"`. The FSM allows only `draft` -> `published`.
- `workspace_kb-update` on a published entry -> 422 `"kb: cannot update a published entry"`. To fix a published entry, deprecate it and create a new entry.
- Unknown `kb_id` -> 404 `"kb: entry not found"`.

## kb-vs-vault-distinction
KB and Vault serve separate roles.
The KB is workspace-scoped. It uses the `KBEntry` problem and solution model with FSM `draft` -> `published` -> `deprecated`.
It supports hybrid FTS and semantic search with `workspace_kb-search`.
Manage KB entries with `workspace_kb-add`, `workspace_kb-publish`, `workspace_kb-deprecate`, `workspace_kb-update`, and `workspace_kb-delete`.
Publishing indexes exactly two RAG documents: `problem` and `solution`.
The Vault stores long-lived, git-tracked Markdown docs in Obsidian. Manage Vault docs with `vault_*` tools.
Use the Vault for full narratives with context and detail, such as scope docs and retrospectives.
The Vault indexes automatically.
In short, Vault stores raw narrative (episodic). KB stores curated distillation with structured `failed_approaches` (semantic).
Do not store file paths, commit changelogs, temporary runtime state, or git code inside the KB.
