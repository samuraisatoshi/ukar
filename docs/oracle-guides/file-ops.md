---
title: "file-ops - Manage codebase files with ukar-code"
domain: tools
tags: [file, codebase, edit, read, write, search, ukar-code]
related_tools: [file_create, file_read, file_read-section, file_write-section, file_edit-lines, file_edit-symbol, file_add-bullet, file_add-heading, file_append-section, file_delete, file_info, file_move, file_search]
search_phrases:
  - how to create or read a file in the codebase with ukar-code
  - how to edit specific lines in a Go or TypeScript file
  - how to add a bullet item or heading in a markdown file
  - how to search files by name or pattern in the repository
  - how to move rename or delete a file in the codebase
  - how to edit a symbol function or struct by name in a Go file
---

## file-ops

The `file_*` tools in `ukar-code` operate on codebase files relative to the workspace root (`FILE_BASE_PATH`).

Groups by operation:
- **Read:** `file_read path="<rel>" offset=N limit=N` reads lines in a window. `file_info path="<rel>"` returns LOC, size, and type.
- **Create and write:**
  - `file_create path="<rel>" content="<text>"` creates a file and fails if the file exists.
  - `file_write-section path="<rel>" heading="<H>" content="<text>"` replaces or creates a section by heading.
  - `file_add-heading path="<rel>" heading="<H>"` inserts a new heading.
  - `file_append-section path="<rel>" heading="<H>" content="<text>"` appends text to the end of a section.
  - `file_add-bullet path="<rel>" heading="<H>" bullet="<item>"` appends a list item inside a section.
- **Surgical edit:**
  - `file_edit-lines path="<rel>" start=N end=N new_content="<text>"` replaces a line range.
  - `file_edit-symbol path="<rel>" symbol="<name>" new_content="<text>"` finds and replaces a symbol by name (function, struct, or constant).
- **Manage:**
  - `file_move from="<rel>" to="<rel>"` moves or renames a file.
  - `file_delete path="<rel>"` deletes a file permanently.
  - `file_search pattern="<glob>" path="<dir>"` lists files matching a pattern.
- **Scratch roots:** Absolute paths in `/tmp`, `/private/tmp`, and the OS temp directory work without registration (card `CD-FILES-SCRATCH-ROOTS`). The env var `UKAR_FILES_SCRATCH_ROOTS` replaces the list, and `off` disables it. Symlinks escaping roots and sensitive files stay blocked.

## file-ops-parameters

- `file_read`: Requires `path`. Optional `offset` and `limit` (1-based line numbers).
- `file_create`: Requires `path` and `content`. Returns 409 if the file exists.
- `file_write-section`: Requires `path`, `heading`, and `content`. Optional `mode`: `replace` (default) or `append`.
- `file_edit-lines`: Requires `path`, inclusive `start` and `end`, and `new_content`. Optional `expected_first_line` and `expected_last_line` guard against drift and reject mismatched edits.
- `file_edit-symbol`: Requires `path`, `symbol`, and `new_content`. Optional `kind` and `container` (class or receiver name) disambiguate duplicate names.
- `file_add-bullet`: Requires `path`, `heading`, and `bullet`.
- `file_add-heading`: Requires `path` and `heading`. Optional `level` (1 to 6, default 2).
- `file_append-section`: Requires `path`, `heading`, and `content`.
- `file_delete`: Requires `path`. Deletion is irreversible.
- `file_move`: Requires `from` and `to`.
- `file_search`: Requires glob `pattern`. Optional base directory `path` (defaults to root).

`file_edit-symbol` (`CD-FILE-EDIT-SYMBOL-REWRITE`) resolves symbols in two tiers:
- **Tier 1 (`domainmap`):** Fast and indexed. Requires an analyzed file in a language with end-of-block extraction (Go, Python, TS, Kotlin, Swift, C, C++, C#). Replaces the full symbol body.
- **Tier 2 (`lsp-fallback-single-line`):** Fallback when domain map data does not exist (unanalyzed files, Rust, or Dart). Replaces only the declaration line.

The response always includes `resolution`: `"domainmap"` (full body) or `"lsp-fallback-single-line"` (declaration line only). It never degrades silently.

## file-ops-example

```
# Read a file window
file_read path="internal/infra/httpapi/kanban/card.go" offset=1 limit=50

# Create a new file
file_create path="docs/oracle-guides/new-guide.md" content="---\ntitle: ...\n---\n"

# Replace a markdown section
file_write-section path="docs/oracle-guides/new-guide.md" heading="Overview" content="Updated section text."

# Edit lines 42-45 in a Go file
file_edit-lines path="internal/core/card.go" start=42 end=45 new_content="func newCard(id string) *Card {\n\treturn &Card{ID: id}\n}"

# Edit a function by name
file_edit-symbol path="internal/core/card.go" symbol="validateStatus" new_content="func validateStatus(s string) error {\n\tif s == \"\" {\n\t\treturn ErrEmptyStatus\n\t}\n\treturn nil\n}"

# Add a bullet to a section
file_add-bullet path="AGENTS.md" heading="Guardrails" bullet="Never commit without a card in doing"

# Search Go files in a subdirectory
file_search pattern="*.go" path="internal/core"

# Read file metadata
file_info path="internal/core/card.go"

# Move a file
file_move from="docs/draft.md" to="docs/oracle-guides/draft.md"

# Delete a file
file_delete path="docs/scratch.md"
```

## file-ops-errors

- `file_create` on an existing file returns 409.
- `file_read` on an invalid path returns 404.
- `file_edit-lines` with `start > end` or out-of-range lines returns 422.
- `file_edit-lines` with mismatched `expected_first_line` or `expected_last_line` returns 400 `"line drift"` and leaves the file unchanged.
- `file_edit-symbol` returns 404 `"symbol not found"` if neither tier finds the symbol.
- `file_edit-symbol` returns 409 `"ambiguous"` for multiple matching names. Pass `kind` or `container` to disambiguate.
- `file_edit-symbol` returns 400 `"looks stale"` when domain map positions do not match the file content. Run `domainmap_analyze` and retry.
- `file_write-section` with a missing heading and `mode=append` creates the section without error.
- `file_delete` on a missing path returns 404.
- `file_move` to an existing destination returns 409.

Paths can be relative to the request workspace or absolute inside the workspace group (orchestrator plus components).
The handler rejects absolute paths outside all group roots (400 / invalid).
See `workspace-lifecycle §workspace-lifecycle-group-filesystem` for group boundaries and path resolution.

Symlinks (`CD-FSGRP-CONFINE-SYMLINK-ESCAPE`, `CD-FSGRP-LINK-ENTRY-FIX`):
- Path resolution follows symlinks in intermediate path components.
- A path that traverses a symlink targeting outside all group roots fails the check. This also applies to dangling symlinks.
- `file_delete` and `file_move` return 400 `"invalid or unsafe path"`.
- `file_create` returns 403 `"path traversal or unsafe path rejected"`. Other reads and writes apply the same rejection.
- **Exception for the final component in `file_delete` and `file_move`:** If the last component is a symlink, the call acts on the symlink itself.
  - `file_delete` deletes the symlink, not its target. You can delete a dangling or escaping symlink this way.
  - `file_move` renames the symlink or replaces a destination symlink without modifying the target.
- Both operations execute inside the group root directory, so swapping a symlink mid-call cannot redirect them.
- `file_move` across two different group roots returns 400 `"from and to must be in the same workspace root"` and leaves both files intact.
- Within the same root, `file_move` creates missing destination parent directories.
- For write requests, `X-Ukar-Workspace` must name a known workspace. An unknown header fails the write (403 on `file_create`, 400 on `file_delete` and `file_move`). It does not fall back to `FILE_BASE_PATH`.
- Without the header, writes still use `FILE_BASE_PATH`. Reads keep the existing fallback behavior.
- A group root directory that does not exist yet (such as a new vault's first document) still resolves its paths.

## file-ops-antipatterns

- Do not use `file_edit-lines` for large changes in fast-changing files. Line numbers drift under concurrent edits. Use `file_edit-symbol` for stable symbols.
- Do not use `file_create` to overwrite an existing file. Use `file_write-section` or `file_edit-lines`.
- Do not run `file_delete` before checking references. Deletion is irreversible.
- Do not run `file_search` with pattern `*` at the repo root. Narrow the scope with `path`.
- Do not read Obsidian `.md` files with `file_read`. Use `vault_read-section` to keep heading and frontmatter structure.
- Always check `resolution` in `file_edit-symbol` responses. `"lsp-fallback-single-line"` replaces only the declaration line. Run `domainmap_analyze` first for full-body edits.
- Do not create symlinks inside the workspace that point outside group roots and traverse them with `file_*`. Reads, writes, deletes, and moves through those symlinks fail. Call `file_delete` on the symlink itself to delete it.
- Do not call `file_delete` or `file_move` on a symlink expecting to delete or rename its target. Both act only on the symlink.
- Do not send an unknown `X-Ukar-Workspace` ID expecting fallback to `FILE_BASE_PATH`. Omit the header if you want the default base.
- Do not call `file_move` to move a file between two different group roots. Create the destination file and delete the source file instead.
