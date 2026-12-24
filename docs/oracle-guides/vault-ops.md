---
title: "vault-ops — Obsidian document manipulation via ukar-code"
domain: tools
tags: [vault, obsidian, markdown, frontmatter, table, document, ukar-code]
related_tools: [vault_create-document, vault_read-section, vault_write-section, vault_read-frontmatter, vault_write-frontmatter, vault_read-table, vault_add-table-row, vault_update-table-row, vault_list-documents, vault_inspect, vault_search, vault_manage, vault_compress-folder]
search_phrases:
  - how to create or read a document in the Obsidian vault via ukar-code
  - how to edit a section or frontmatter in a vault markdown document
  - how to add or update a row in a vault markdown table
  - how to list search or inspect vault documents
  - how to move delete or compress an Obsidian vault folder
  - how to write YAML frontmatter in an Obsidian document
---

## vault-ops

The `vault_*` tools in `ukar-code` operate on Obsidian `.md` files relative to the effective workspace vault root. The proxy injects `X-Ukar-Workspace` from `cwd` (CD-689). The server resolves `<workspace.Directory>/<workspace.VaultRel>`. `VaultRel` defaults to `"obsidian-vault"`, but workspaces can override it (for example, UKAR-CLI-V3 uses `obsidian_vault`).

Never assume the vault points to the Ukar `obsidian-vault/` directory. Every `vault_*` tool shares this resolution (CD-VAULT-WORKSPACE-SCOPE-HARDENING). When `X-Ukar-Workspace` fails to resolve, the call fails explicitly instead of falling back silently.

Use `vault_*` instead of generic `file_*` tools for markdown documents with headings and frontmatter.

### Tool groups

- Documents: `vault_create-document` creates a file. `vault_inspect` returns headings and frontmatter without reading the body. `vault_list-documents` lists `.md` files in a folder. `vault_search` runs text search across vault files.
- Sections: `vault_read-section` reads one heading section. `vault_write-section` replaces or creates a section.
- Frontmatter: `vault_read-frontmatter` returns YAML as an object. `vault_write-frontmatter` replaces the entire frontmatter block.
- Tables: `vault_read-table` returns rows as an array. `vault_add-table-row` appends a row. `vault_update-table-row` updates a 0-based row by index.
- Management: `vault_manage` deletes or moves a document. `vault_compress-folder` compresses a folder into a zip archive.

## vault-ops-parameters

- `vault_create-document`: requires `path` (vault-relative, such as `12-Scope-Docs/CD-1081.md`) and `content`.
- `vault_read-section` and `vault_write-section`: require `path` and `heading` (without `#`). `vault_write-section` accepts optional `mode` (`replace` default or `append`).
- `vault_read-frontmatter`: requires `path`.
- `vault_write-frontmatter`: requires `path` and `data` (key/value object replacing the entire `---` block).
- `vault_read-table`, `vault_add-table-row`, `vault_update-table-row`: require `path` and `heading`. `vault_update-table-row` also requires `index` (0-based integer) and `row` (string array).
- `vault_list-documents`: optional `path` directory (defaults to vault root).
- `vault_inspect`: requires `path`.
- `vault_search`: requires `query`; optional `path` base directory.
- `vault_manage`: requires `path` and `op` (`delete|move`); `dest` required when `op=move`.
- `vault_compress-folder`: requires `path`.

## vault-ops-example

```
# Create a scope document
vault_create-document path="12-Scope-Docs/CD-1081-oracle-guides-ukar-code.md" content="---\ncard_id: CD-1081\nstatus: planned\n---\n\n## Objective\n..."

# Read a section by heading
vault_read-section path="12-Scope-Docs/CD-1081-oracle-guides-ukar-code.md" heading="Status"

# Update a section
vault_write-section path="12-Scope-Docs/CD-1081-oracle-guides-ukar-code.md" heading="Status" content="implemented"

# Read frontmatter
vault_read-frontmatter path="12-Scope-Docs/CD-1081-oracle-guides-ukar-code.md"
# Returns: {card_id: "CD-1081", status: "planned"}

# Replace frontmatter
vault_write-frontmatter path="12-Scope-Docs/CD-1081-oracle-guides-ukar-code.md" data={"card_id":"CD-1081","epic":"EP-109","status":"implemented"}

# Read a table in a section
vault_read-table path="12-Scope-Docs/CD-1081.md" heading="Guides to create"
# Returns: [["file-ops.md","tools","file_create, file_read..."],...]

# Add a table row
vault_add-table-row path="12-Scope-Docs/CD-1081.md" heading="Guides to create" row=["vault-ops.md","tools","vault_create-document..."]

# Update table row 0
vault_update-table-row path="12-Scope-Docs/CD-1081.md" heading="Guides to create" index=0 row=["file-ops.md","tools","12 tools"]

# Inspect structure
vault_inspect path="12-Scope-Docs/CD-1081-oracle-guides-ukar-code.md"
# Returns: {headings: ["Objective", "Scope", "Status"], frontmatter: {...}}

# List documents in a folder
vault_list-documents path="12-Scope-Docs"

# Search content
vault_search query="oracle guides ukar-code"

# Move a document
vault_manage path="draft.md" op="move" dest="12-Scope-Docs/draft.md"

# Delete a document
vault_manage path="12-Scope-Docs/obsolete.md" op="delete"
```

## vault-ops-errors

- Existing path on `vault_create-document` returns 409.
- Missing heading on `vault_read-section` returns 404 (`"section not found"`).
- Invalid `data` on `vault_write-frontmatter` returns 422.
- Out-of-range `index` on `vault_update-table-row` returns 422 (`"row index out of range"`).
- Missing markdown table on `vault_read-table` returns an empty array, not an error.
- Missing `dest` on `vault_manage op=move` returns 400.
- Missing path on `vault_compress-folder` returns 404.
- Absolute or escaping paths return 400 (`"path outside vault"`).
- Unresolved `X-Ukar-Workspace` returns 500 naming `workspace_id`. It never falls back to the Ukar vault (CD-VAULT-WORKSPACE-SCOPE-HARDENING). In a real incident, an agent from another workspace read 1,339 Ukar docs (`12-Scope-Docs`, `SIF-USA`) and wrote to the wrong repository. Omitting the header preserves legacy single-workspace mode.

Missing heading on `vault_add-table-row` or `vault_update-table-row` returns 404 (`"section ... not found"`), matching `vault_read-section` (CD-VAULT-TABLE-ERR-NOTFOUND-FIX). Obsidian heading anchors cause the most common mismatch. For `## Title {#my-anchor}`, the parser keeps `{#my-anchor}` inside the heading text. Run `vault_inspect` first and copy the exact heading text. Alternatively, read with `vault_read-section`, edit the markdown table, and save with `vault_write-section mode=replace`.

## vault-ops-antipatterns

- Do not use `file_read` or `file_write` on vault `.md` files. Plain text writes can corrupt YAML frontmatter.
- Do not replace full frontmatter with `vault_write-frontmatter` to change one key. Read first, edit the key, then write the full object.
- Do not use `vault_write-section mode=replace` when subheadings exist. Replace deletes subheadings; use `vault_append-section` instead.
- Do not use `vault_search` instead of `rag_oracle-search`. `vault_search` scans vault text; `rag_oracle-search` runs semantic search over indexed Oracle guides.
- Do not assume `vault_inspect` or `vault_search` hits belong to your workspace. Confirm `workspace_info directory=<cwd>` before writing. Unexpected Ukar folders (`12-Scope-Docs`, `SIF-USA`) indicate a bad `X-Ukar-Workspace` header. Stop and diagnose before writing.
