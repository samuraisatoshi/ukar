---
title: "data-xml — read write and manage XML documents in Ukar"
domain: tools
tags: [xml, data, keys, schema, search, delete, ukar-data]
related_tools: [xml_get, xml_set, xml_list-keys, xml_schema, xml_search, xml_delete-key]
search_phrases:
  - how to read a node from an XML file in Ukar
  - how to write a value to an XML document via MCP
  - how to list elements in an XML file in Ukar
  - how to search text inside an XML file in Ukar
  - how to delete a node from an XML file in Ukar
  - how to view the schema of an XML file in Ukar
---

## data-xml

These `ukar-data` tools provide typed access to XML files such as `pom.xml`, `AndroidManifest.xml`, and Spring configs.

- `xml_get`: reads a node value using a simplified XPath-like path (dot notation with `@attr` for attributes).
- `xml_set`: writes or replaces the content of a node.
- `xml_list-keys`: lists child elements of a node or the document root.
- `xml_schema`: returns the inferred structure of the document.
- `xml_search`: searches text across XML elements and attributes.
- `xml_delete-key`: deletes a node from the document.

## data-xml-parameters

All `path` values are relative to `FILE_BASE_PATH` on `ukar-data`.
`key` uses simplified dot notation: `"project.version"` for elements, or `"dependency@version"` for attributes (when supported by the parser).

- `xml_get`: mandatory `workspaceId`, `path`, and `key`.
- `xml_set`: mandatory `workspaceId`, `path`, `key`, and `value`.
- `xml_list-keys`: mandatory `workspaceId` and `path`. Optional `key` (default: document root).
- `xml_schema`: mandatory `workspaceId` and `path`.
- `xml_search`: mandatory `workspaceId`, `path`, and `query`. Optional `case_sensitive` (bool, default `false`).
- `xml_delete-key`: mandatory `workspaceId`, `path`, and `key`.

## data-xml-example

```
# Read project version in pom.xml
xml_get workspaceId="UKAR" path="pom.xml" key="project.version"
# Returns: "1.0.0-SNAPSHOT"

# Update version
xml_set workspaceId="UKAR" path="pom.xml" key="project.version" value="1.1.0"

# List child elements of root
xml_list-keys workspaceId="UKAR" path="pom.xml"
# Returns: ["groupId", "artifactId", "version", "dependencies", "build"]

# List child elements under dependencies
xml_list-keys workspaceId="UKAR" path="pom.xml" key="dependencies"
# Returns: ["dependency", "dependency", ...] (with implicit indexes)

# Search text in XML elements
xml_search workspaceId="UKAR" path="pom.xml" query="spring-boot"
# Returns: [{path:"dependencies.dependency[2].artifactId", value:"spring-boot-starter"}]

# Inspect document schema
xml_schema workspaceId="UKAR" path="pom.xml"
# Returns: hierarchical structure with inferred types

# Delete obsolete element
xml_delete-key workspaceId="UKAR" path="pom.xml" key="dependencies.dependency[3]"
```

## data-xml-errors

- `xml_get` with a missing `key` returns HTTP 404: `"node not found"`.
- `xml_set` on a non-XML file returns HTTP 422: `"parse error"`.
- `xml_search` with no matches returns an empty list (no error).
- `xml_delete-key` with a missing node returns HTTP 404.
- Malformed XML (unclosed tags) returns HTTP 422: `"invalid XML"`.
- `xml_set` on a non-leaf node (a node with children) returns HTTP 422: `"cannot set value on non-leaf node"`. Run `xml_delete-key` and set individual child nodes instead.

## data-xml-antipatterns

- Do not edit XML with `file_edit-lines` in `ukar-code`. Text edits can reorder attributes or break whitespace. Use `xml_set` for typed updates.
- Do not use `xml_search` when you know the node path. `xml_get` is faster and returns the typed value directly.
- Do not run `xml_delete-key` on a parent node without checking its children. Run `xml_list-keys` first to confirm a leaf node or intentional subtree deletion.
- Run `xml_schema` before editing large XML documents with complex namespaces (for example `AndroidManifest.xml`).
