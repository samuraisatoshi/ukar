---
title: "data-yaml — read write and manage YAML documents in Ukar"
domain: tools
tags: [yaml, data, keys, schema, search, comment, ukar-data]
related_tools: [yaml_list-keys, yaml_schema, yaml_search, yaml_delete-key, yaml_add-comment, data-yaml-get, data-yaml-set]
search_phrases:
  - how to read a field from a YAML file in Ukar
  - how to write a value to a YAML document via MCP
  - how to search text inside a YAML file in Ukar
  - how to add a comment to a YAML file in Ukar
  - how to delete a key from a YAML file in Ukar
  - difference between data-yaml-get and yaml_search in Ukar
---

## data-yaml

These `ukar-data` tools provide typed access to YAML documents, plus inline comment support and text search.

- `data-yaml-get`: reads a value at a dot-notation key path.
- `data-yaml-set`: writes or replaces a value while keeping the rest of the document and comments intact.
- `yaml_list-keys`: lists top-level keys or keys in a nested object.
- `yaml_schema`: returns the inferred schema of the YAML document.
- `yaml_search`: searches text across YAML keys and values.
- `yaml_delete-key`: deletes a key from the document.
- `yaml_add-comment`: adds or replaces the inline comment on a YAML key.

## data-yaml-parameters

All `path` values are relative to `FILE_BASE_PATH` on `ukar-data`.

- `data-yaml-get`: mandatory `workspaceId`, `path`, and `key`.
- `data-yaml-set`: mandatory `workspaceId`, `path`, `key`, and `value`.
- `yaml_list-keys`: mandatory `workspaceId` and `path`. Optional `key` (default: document root).
- `yaml_schema`: mandatory `workspaceId` and `path`.
- `yaml_search`: mandatory `workspaceId`, `path`, and `query`. Optional `case_sensitive` (bool, default `false`).
- `yaml_delete-key`: mandatory `workspaceId`, `path`, and `key`.
- `yaml_add-comment`: mandatory `workspaceId`, `path`, `key`, and `comment`.

## data-yaml-example

```
# Read a field from a deploy manifest
data-yaml-get workspaceId="UKAR" path="deploy/manifest.yaml" key="service.image"
# Returns: "ghcr.io/samuraisatoshi/ukar-core:latest"

# Update image tag
data-yaml-set workspaceId="UKAR" path="deploy/manifest.yaml" key="service.image" value="ghcr.io/samuraisatoshi/ukar-core:v1.2.3"

# List document keys
yaml_list-keys workspaceId="UKAR" path="deploy/manifest.yaml"
# Returns: ["service", "resources", "env", "health_check"]

# Search text inside YAML
yaml_search workspaceId="UKAR" path="deploy/manifest.yaml" query="memory"
# Returns: [{line:12, key:"resources.limits.memory", value:"512Mi"}]

# Add an explanatory comment
yaml_add-comment workspaceId="UKAR" path="deploy/manifest.yaml" key="resources.limits.memory" comment="Increased in CD-1090 — RAG indexing workload"

# Delete obsolete key
yaml_delete-key workspaceId="UKAR" path="deploy/manifest.yaml" key="legacy.v1_compat"

# Inspect document schema
yaml_schema workspaceId="UKAR" path="deploy/manifest.yaml"
```

## data-yaml-errors

- `data-yaml-get` with a missing `key` returns HTTP 404: `"key not found"`.
- `data-yaml-set` on a non-YAML file returns HTTP 422: `"parse error"`.
- `yaml_search` with no matches returns an empty list (no error).
- `yaml_add-comment` with a missing `key` returns HTTP 404.
- `yaml_delete-key` with a missing `key` returns HTTP 404.
- YAML files with tab characters return HTTP 422: `"tabs not allowed in YAML"`.

## data-yaml-antipatterns

- Do not use `data-yaml-set` to rewrite an entire document. It keeps existing comments and formatting, which is its main advantage over full replacement.
- Do not use `yaml_search` when you know the key. `data-yaml-get` returns the typed value directly.
- Note that `yaml_add-comment` overwrites existing comments with no warning. Read the field with `data-yaml-get` first if a comment can matter.
- Do not confuse `data-yaml-get` (typed key lookup) with `yaml_search` (text search). Use `yaml_search` only when the key path is unknown.
