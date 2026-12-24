---
title: "lsp-nav - code navigation and analysis via LSP in ukar-code"
domain: tools
tags: [lsp, navigation, symbols, references, definition, ukar-code]
related_tools: [lsp_document-symbols, lsp_find-references, lsp_goto-definition, lsp_workspace-symbols]
search_phrases:
  - how to list symbols of a Go or TypeScript file via LSP
  - how to find references to a function or struct in the codebase
  - how to go to the definition of a symbol via LSP in Ukar
  - how to search symbols across the workspace by name or pattern
  - how to use LSP to navigate code without find or grep
---

## lsp-nav

The `lsp_*` tools in `ukar-code` use the Language Server Protocol for semantic codebase navigation. They replace `find` and `grep` when you locate symbols, references, and definitions. `lsp_document-symbols path="<rel>"` lists all symbols (functions, structs, constants, types) in a file with line and kind. `lsp_find-references symbol="<name>" path="<rel>"` finds every occurrence of a symbol in the workspace across files. `lsp_goto-definition symbol="<name>" path="<rel>"` returns the exact file and line of a symbol definition. `lsp_workspace-symbols query="<pattern>"` searches symbols by name or pattern across the workspace and returns `{name, kind, location}`. All tools return `{file, line, column}` locations. Pass those locations to `file_read` to inspect context.

## lsp-nav-parameters

- `lsp_document-symbols`: `path` is mandatory (relative to workspace root).
- `lsp_find-references`: `symbol` is mandatory; `path` is optional (omitting it searches the whole workspace); `include_declaration` is optional bool (default `true`).
- `lsp_goto-definition`: `symbol` is mandatory; `path` is optional (disambiguates symbols that share a name across packages).
- `lsp_workspace-symbols`: `query` is mandatory (substring or regex); `kind` is optional (`function`, `struct`, `interface`, `const`, `variable`, `method`).

## lsp-nav-example

```
# List symbols in a file
lsp_document-symbols path="internal/core/card.go"
# Returns: [{name:"Card", kind:"struct", line:12}, {name:"validateStatus", kind:"function", line:45}, ...]

# Find all references
lsp_find-references symbol="validateStatus" path="internal/core/card.go"
# Returns: [{file:"internal/core/card.go", line:45}, {file:"internal/httpapi/card_handler.go", line:87}]

# Go to definition
lsp_goto-definition symbol="ErrEmptyStatus" path="internal/core/card.go"
# Returns: {file:"internal/core/errors.go", line:12, column:2}

# Search by pattern across the workspace
lsp_workspace-symbols query="validate" kind="function"
# Returns: [{name:"validateStatus", kind:"function", location:{file:"...", line:45}}, ...]

# Typical navigation flow
lsp_goto-definition symbol="kanbanCard" path="internal/infra/httpapi/kanban/card.go"
# -> {file:"internal/domain/kanban/card.go", line:23}
file_read path="internal/domain/kanban/card.go" offset=20 limit=15
```

## lsp-nav-errors

- `lsp_document-symbols` with missing `path` -> 404.
- `lsp_find-references` with missing symbol -> returns an empty array (not 404).
- `lsp_goto-definition` with ambiguous symbol (same name in multiple packages) -> returns multiple results. Pass `path` to disambiguate.
- `lsp_workspace-symbols` with short query (< 2 chars) -> 422 `"query too short"`.
- Unsupported file extension with no language server -> 422 `"no LSP server for file type"`.

## lsp-nav-antipatterns

- Do not run `find` or `grep` in Bash to locate symbols in the Ukar codebase. `lsp_find-references` and `lsp_workspace-symbols` understand syntax and avoid string false positives.
- Do not call `lsp_workspace-symbols` with generic queries like `"id"` or `"error"`. They return hundreds of matches. Filter by `kind` or use a specific query.
- Do not use `lsp_find-references` instead of `domainmap_where-is` to navigate domains. `domainmap_where-is` knows DDD boundaries; `lsp_find-references` is syntactic only.
- Do not omit `path` in `lsp_goto-definition` when multiple packages share the symbol name. Without context, the tool can return the wrong package.
