---
title: "data-json — read write and manage JSON documents in Ukar"
domain: tools
tags: [json, data, keys, schema, array, delete, ukar-data]
related_tools: [json_list-keys, json_schema, json_array-push, json_delete-key, data-json-get, data-json-set, data_csv-query]
search_phrases:
  - how to read a field from a JSON file in Ukar
  - how to write a value to a JSON document via MCP
  - how to list keys in a JSON file in Ukar
  - how to append an element to a JSON array in Ukar
  - how to delete a key from a JSON file in Ukar
  - difference between data-json-get and json_list-keys in Ukar
---

## data-json

These `ukar-data` tools provide typed access to JSON documents.

- `data-json-get`: reads a value at a dot-notation key path (for example `"server.port"`).
- `data-json-set`: writes or replaces a value and keeps the rest of the document intact.
- `json_list-keys`: lists top-level keys, or keys inside the object at `key`.
- `json_schema`: returns the inferred schema (types and structure) of the JSON document.
- `json_array-push`: appends an element to an existing array at `key`.
- `json_delete-key`: deletes a key and its value from the document.

## data-json-parameters

All `path` values are relative to `FILE_BASE_PATH` on `ukar-data` (default: `$PROJECT_ROOT`).

- `data-json-get`: mandatory `workspaceId`, `path` (for example `"config/settings.json"`), and `key` (dot notation, for example `"database.host"`).
- `data-json-set`: mandatory `workspaceId`, `path`, `key`, and `value` (any JSON-serializable value).
- `json_list-keys`: mandatory `workspaceId` and `path`. Optional `key` (default: document root).
- `json_schema`: mandatory `workspaceId` and `path`.
- `json_array-push`: mandatory `workspaceId`, `path`, `key`, and `value`.
- `json_delete-key`: mandatory `workspaceId`, `path`, and `key`.

## data-json-example

```
# Read port configuration
data-json-get workspaceId="UKAR" path="config/ukar.json" key="server.port"
# Returns: 6583

# Write new value
data-json-set workspaceId="UKAR" path="config/ukar.json" key="server.port" value=6584

# List top-level keys
json_list-keys workspaceId="UKAR" path="config/ukar.json"
# Returns: ["server", "database", "logging"]

# List keys inside an object
json_list-keys workspaceId="UKAR" path="config/ukar.json" key="server"
# Returns: ["port", "host", "timeout"]

# Inspect document schema
json_schema workspaceId="UKAR" path="config/ukar.json"
# Returns: {type:"object", properties:{server:{type:"object",...},...}}

# Append element to array
json_array-push workspaceId="UKAR" path="config/ukar.json" key="allowed_origins" value="https://app.example.com"

# Delete key
json_delete-key workspaceId="UKAR" path="config/ukar.json" key="legacy.deprecated_flag"
```

## data-json-errors

- `data-json-get` with a missing `key` returns HTTP 404: `"key not found"`.
- `data-json-set` on a non-JSON file returns HTTP 422: `"parse error"`.
- `json_array-push` on a non-array key returns HTTP 422: `"target is not an array"`.
- `json_delete-key` with a missing `key` returns HTTP 404.
- `data-json-get` on a missing file returns HTTP 404.
- Malformed JSON (invalid syntax) returns HTTP 422: `"invalid JSON"`.

## data-json-antipatterns

- Do not use `data-json-set` to replace an entire document. Use it for specific fields. Use `file_write` in `ukar-code` for full replacement.
- Do not infer the schema by hand. Run `json_schema` for consistent, reliable output.
- Do not call `json_array-push` before checking that the key exists and holds an array. Run `json_list-keys` first when the schema is unknown.
- Do not pass absolute paths in `path`. `ukar-data` resolves paths relative to `FILE_BASE_PATH`. Absolute paths cause permission errors or HTTP 404.
