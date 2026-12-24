---
title: "data-plist - read, write, and manage plist files in Ukar"
domain: tools
tags: [plist, data, keys, schema, search, delete, ios, macos, ukar-data]
related_tools: [plist_get, plist_set, plist_list-keys, plist_schema, plist_search, plist_delete-key]
search_phrases:
  - how to read a field from a plist file in Ukar
  - how to write a value to a plist file via MCP
  - how to list keys in a plist file in Ukar
  - how to search text inside a plist file in Ukar
  - how to delete a key from a plist file in Ukar
  - how to view the schema of a plist file in Ukar
---

## data-plist

These `ukar-data` tools provide typed access to Apple Property List (`.plist`) files in XML or binary format.
Use them for iOS and macOS configs, `Info.plist`, and entitlements.

- `plist_get`: reads a value at a dot-notation key path.
- `plist_set`: writes or replaces a value and keeps the rest of the document intact.
- `plist_list-keys`: lists top-level keys or keys in a nested dictionary.
- `plist_schema`: returns the inferred structure and types of the plist.
- `plist_search`: searches text across plist keys and values.
- `plist_delete-key`: deletes a key and its value.

## data-plist-parameters

All `path` values are relative to `FILE_BASE_PATH` on `ukar-data`.
The tools convert binary plist files automatically during reads and writes. They write each file back in its original format.

- `plist_get`: requires `workspaceId`, `path`, and `key`.
- `plist_set`: requires `workspaceId`, `path`, `key`, and `value` (string, number, bool, array, or dict).
- `plist_list-keys`: requires `workspaceId` and `path`. Optional `key` defaults to the document root.
- `plist_schema`: requires `workspaceId` and `path`.
- `plist_search`: requires `workspaceId`, `path`, and `query`. Optional `case_sensitive` (bool, default `false`).
- `plist_delete-key`: requires `workspaceId`, `path`, and `key`.

## data-plist-example

```
# Read bundle identifier from Info.plist
plist_get workspaceId="UKAR" path="ios/MyApp/Info.plist" key="CFBundleIdentifier"

# Update bundle version
plist_set workspaceId="UKAR" path="ios/MyApp/Info.plist" key="CFBundleShortVersionString" value="2.1.0"

# List top-level keys in the plist
plist_list-keys workspaceId="UKAR" path="ios/MyApp/Info.plist"
# Returns: ["CFBundleIdentifier", "CFBundleVersion", "CFBundleShortVersionString", "NSAppTransportSecurity", ...]

# Search usage permissions in the plist
plist_search workspaceId="UKAR" path="ios/MyApp/Info.plist" query="NSCamera"
# Returns: [{key:"NSCameraUsageDescription", value:"Required to scan menus"}]

# Inspect plist schema
plist_schema workspaceId="UKAR" path="ios/MyApp/Info.plist"

# Delete obsolete key
plist_delete-key workspaceId="UKAR" path="ios/MyApp/Info.plist" key="NSAllowsArbitraryLoads"
```

Example output from `plist_get`: `"dev.ukar.myapp"`.

## data-plist-errors

- `plist_get` with a missing `key` returns HTTP 404: `"key not found"`.
- `plist_set` on a corrupt binary plist returns HTTP 422: `"parse error"`.
- `plist_search` with no matches returns an empty list (no error).
- `plist_delete-key` with a missing `key` returns HTTP 404.
- Invalid plist format returns HTTP 422: `"invalid plist format"`.
- `plist_set` with an incompatible value type (for example, a string where the file expects a dict) returns HTTP 422: `"type mismatch"`.

## data-plist-antipatterns

- Do not edit binary plist files with `file_edit-lines` in `ukar-code`. Binary plists are not plain text. Use `plist_set`.
- Do not use dot notation for array indexes. Use `[n]` notation (for example `"UIBackgroundModes[0]"`). Check with `plist_list-keys` first.
- Do not use `plist_search` when you know the key. `plist_get` returns the typed value directly.
- Quote or escape keys that contain literal dots, such as entitlement namespaces (`com.apple.developer.push-notifications`).
