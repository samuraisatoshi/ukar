---
title: "workspace-kb - structured workspace knowledge base (problem-solution, CRUD)"
domain: patterns
tags: [workspace, kb, knowledge, search, publish, draft, update, deprecate, crud]
related_tools: [workspace_kb-add, workspace_kb-update, workspace_kb-get, workspace_kb-list, workspace_kb-search, workspace_kb-publish, workspace_kb-deprecate, workspace_kb-delete, workspace_kb-session-load]
search_phrases:
  - how to add an entry to the workspace KB
  - how to publish or deprecate a knowledge entry
  - how to search problems and solutions in the knowledge base
  - how to load KB context into a work session
  - how to update a draft or published knowledge entry
  - how to fix published knowledge without duplicates using workspace_kb-update merge and re-index
  - workspace_kb-update accepts published entries and does not lock after publish (CD-KB-TIP-CRUD)
  - what is the lifecycle of a KB entry (draft published deprecated)
---

## workspace-kb-overview

Workspace KB stores structured problem-and-solution knowledge for a workspace. The entry lifecycle is `draft` -> `published` -> `deprecated`.

- `workspace_kb-add workspace_id="MYWSP" problem="..." solution="..."` creates a draft entry. It accepts `rationale`, `solution_context`, `failed_approaches` (array of `{description, reason}`), and `tags`.
- `workspace_kb-publish kb_id="<id>"` publishes a draft. Only published entries enter search and RAG indexing (2 RAG documents: problem and solution).
- `workspace_kb-update kb_id="<id>"` updates mutable fields on a **draft or published** entry (`CD-KB-TIP-CRUD`). Update published knowledge in place instead of using deprecate plus add-new. Deprecate plus add-new creates two conflicting official entries. Updates merge fields: only sent fields change, and omitted fields keep their current values. Updating a published entry re-indexes both RAG documents. Only `deprecated` entries are immutable (`422`).
- `workspace_kb-get kb_id="<id>"` returns one entry by ID.
- `workspace_kb-list workspace_id="MYWSP"` lists entries with optional `status` (`draft|published|deprecated`) and `tags` filters.
- `workspace_kb-search workspace_id="MYWSP" query="..."` runs hybrid search (FTS plus semantic) on published entries.
- `workspace_kb-deprecate kb_id="<id>"` marks an entry as deprecated without deleting it.
- `workspace_kb-delete kb_id="<id>"` deletes an entry permanently.
- `workspace_kb-session-load workspace_id="MYWSP"` loads top-k published entries as a markdown block for LLM context.

## workspace-kb-parameters

- `workspace_kb-add`: Requires `workspace_id`, `problem`, and `solution`. `failed_approaches` is an array of `{description, reason}` for prior attempts. `tags` is an array of strings.
- `workspace_kb-search`: Requires `workspace_id` and `query`. Optional `k` limits result count.
- `workspace_kb-session-load`: Requires `workspace_id`. Optional `k` limits loaded entries (the default varies).
- `workspace_kb-list`: Optional `status` enum (`draft|published|deprecated`) and `tags` filter array.
- `workspace_kb-update`: Requires `kb_id`. Accepts draft or published entries. Performs a partial merge on `problem`, `solution`, `solution_context`, `rationale`, `failed_approaches`, and `tags`. Omitted fields keep their current values.
- `workspace_kb-publish`, `workspace_kb-deprecate`, and `workspace_kb-delete`: Require `kb_id` only.

## workspace-kb-example

```text
# Capture new knowledge
workspace_kb-add workspace_id="UKAR" problem="oracle.reindex returns violations_skipped for search_phrases with | YAML block" solution="Use list format - item, never | block." tags=["oracle","frontmatter"]
# Returns: {kb_id: "uuid-abc"}

# Enrich before publishing (merge: only sent fields change)
workspace_kb-update kb_id="uuid-abc" rationale="parseFrontmatter is a light KV parser without full YAML support"

# Publish so search can find it
workspace_kb-publish kb_id="uuid-abc"

# Fix published knowledge in place (re-indexes RAG; no deprecate+add needed)
workspace_kb-update kb_id="uuid-abc" solution="Use list format - item; parseFrontmatter ignores | block and >- folded."

# Search (reflects the update)
workspace_kb-search workspace_id="UKAR" query="oracle frontmatter search_phrases"
```

## workspace-kb-errors

- `workspace_kb-add` without `problem` or `solution`: `400`.
- Non-existent `workspace_id`: `404`.
- `workspace_kb-update` on a `deprecated` entry: `422` `"cannot update a deprecated entry"`. Published entries stay editable with merge and re-index.
- `workspace_kb-update` with non-existent `kb_id`: `404`.
- `workspace_kb-publish` on an already published entry: `422`.
- `workspace_kb-get` with non-existent ID: `404`.
- `workspace_kb-search` without `query`: `400`. If no published entries exist, it returns an empty array (not `404`).
- `workspace_kb-delete` on a published entry: `422` `"deprecate first"`.

## workspace-kb-antipatterns

- Fix published knowledge in place with `workspace_kb-update` (merge and re-index). Do not deprecate the old entry and add a new one. That creates two conflicting official entries (`CD-KB-TIP-CRUD` fixed this).
- Do not use `workspace_kb-delete` to fix mistakes. Use `workspace_kb-deprecate` to keep history.
- Always call `workspace_kb-publish` after `workspace_kb-add`. Drafts do not appear in search or session-load results.
- Do not confuse `workspace_kb` with `workspace_tip`. KB stores structured problem-and-solution knowledge with context and rationale. Tips store short operational notes.
