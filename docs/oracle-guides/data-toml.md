---
title: "data-toml — read write and manage TOML files in Ukar"
domain: tools
tags: [toml, data, keys, schema, search, delete, config, ukar-data]
related_tools: [toml_get, toml_set, toml_list-keys, toml_schema, toml_search, toml_delete-key]
search_phrases:
  - how to read a field from a TOML file in Ukar
  - how to write a value to a TOML file via MCP
  - how to list keys in a TOML file in Ukar
  - how to search text inside a TOML file in Ukar
  - how to delete a key from a TOML file in Ukar
  - how to view the schema of a TOML file in Ukar
---

## data-toml

These `ukar-data` tools provide typed access to TOML files such as `Cargo.toml`, `pyproject.toml`, and `config.toml`.

- `toml_get`: reads a value at a dot-notation key path. The parser maps sections to dots (`[server]` -> `server.port`).
- `toml_set`: writes or replaces a value while keeping comments and document structure.
- `toml_list-keys`: lists top-level keys or keys in a section.
- `toml_schema`: returns the inferred structure and types of the document.
- `toml_search`: searches text across TOML keys and values.
- `toml_delete-key`: deletes a key or section from the document.

## data-toml-parameters

Access `[[array-of-tables]]` sections with array indexes (for example `dependencies[0].name`).

- `toml_get`: mandatory `workspaceId`, `path`, and `key`.
- `toml_set`: mandatory `workspaceId`, `path`, `key`, and `value` (string, int, float, bool, datetime, array, or inline table).
- `toml_list-keys`: mandatory `workspaceId` and `path`. Optional `key` (default: document root).
- `toml_schema`: mandatory `workspaceId` and `path`.
- `toml_search`: mandatory `workspaceId`, `path`, and `query`. Optional `case_sensitive` (bool, default `false`).
- `toml_delete-key`: mandatory `workspaceId`, `path`, and `key`.

## data-toml-example

```
# Read package version in Cargo.toml
toml_get workspaceId="UKAR" path="Cargo.toml" key="package.version"
# Returns: "0.1.0"

# Update version
toml_set workspaceId="UKAR" path="Cargo.toml" key="package.version" value="0.2.0"

# List top-level keys
toml_list-keys workspaceId="UKAR" path="Cargo.toml"
# Returns: ["package", "dependencies", "dev-dependencies", "build-dependencies", "profile"]

# List subsection keys
toml_list-keys workspaceId="UKAR" path="Cargo.toml" key="profile"
# Returns: ["release", "dev"]

# Search for a dependency by name
toml_search workspaceId="UKAR" path="Cargo.toml" query="tokio"
# Returns: [{key:"dependencies.tokio", value:{version:"1.0", features:["full"]}}]

# Inspect document schema
toml_schema workspaceId="UKAR" path="Cargo.toml"

# Delete obsolete profile key
toml_delete-key workspaceId="UKAR" path="Cargo.toml" key="profile.bench"
```

## data-toml-errors

- `toml_get` with a missing `key` returns HTTP 404: `"key not found"`.
- `toml_set` on a non-TOML file returns HTTP 422: `"parse error"`.
- `toml_search` with no matches returns an empty list (no error).
- `toml_delete-key` with a missing `key` returns HTTP 404.
- Invalid TOML syntax returns HTTP 422: `"invalid TOML"`.
- `toml_set` with an invalid RFC 3339 datetime returns HTTP 422: `"invalid datetime format"`.
- `toml_delete-key` on a section with nested keys deletes the entire section and its children. You cannot undo this without a backup.

## data-toml-antipatterns

- Do not edit TOML with `file_edit-lines` in `ukar-code`. It can shift or drop comments. `toml_set` keeps comments intact.
- Do not guess how the parser maps `[server]` versus inline tables (`server = {port = 8080}`). The parser maps both to `server.port`. Check with `toml_schema` when unsure.
- Do not run `toml_delete-key` on an `[[array-of-tables]]` index without checking side effects. Deleting a middle index reindexes later elements.
- Use the full key path for nested sections in `pyproject.toml` (use `tool.poetry.version`, not `poetry.version`).
