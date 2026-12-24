---
title: "domainmap-entities - re-analysis, contracts, and interface conformance in Ukar"
domain: tools
tags: [domainmap, entity-enrich, contract, register, architecture, ukar-code]
related_tools: [domainmap_entity-enrich, domainmap_contract-list, domainmap_contract-register]
search_phrases:
  - domainmap_entity-enrich is an alias of domainmap.analyze
  - how to register an interface contract in the Ukar domain map
  - how to list contracts defined for a workspace in Ukar
  - difference between domainmap_entity-enrich and domainmap_analyze
  - domainmap entity-enrich contract-list contract-register
---

## domainmap-entities

`domainmap_entity-enrich` is an alias of `domainmap.analyze`.
In code, `handleEntityEnrich` calls `AnalyzeService.Analyze` directly.
It runs full workspace re-extraction and re-embedding with the same request and response as `domainmap.analyze`.
It does not add curated metadata (tags, description, or owner) to a single entity. The domain map does not support that feature.

`domainmap_contract-list workspace_id="W"` lists the interface contracts that the workspace registers.
`domainmap_contract-register workspace_id="W"` registers a new `Contract`.
A `Contract` defines an interface (`interface_fqn`) that the workspace expects to satisfy.
Later, `domainmap_conformance-check` and `domainmap_gate-check` verify it. See `domainmap-governance.md`.

## domainmap-entities-parameters

- `domainmap_entity-enrich`:
  - `workspace_id` (required).
  - `root` (optional): Absolute path. Omit it to use the registered workspace directory.
  - `root_name` (optional): Name of a root registered via `domainmap.roots-add`. The tool ignores it when you pass `root`.
  - `mode` (optional): `"syntax"` (default) or `"type_check"`.
  - `language` (optional): Filters to one extractor. Omit it to extract all languages, or to use the root language when resolved via `root_name`.
  - Returns the same format as `domainmap.analyze`.
- `domainmap_contract-list`:
  - `workspace_id` (required). No filter parameters exist, including no `status` parameter.
  - Returns `{contracts: [Contract]}`.
  - Each `Contract` contains `ID`, `Name`, `InterfaceFQN`, `WorkspaceID`, and `Metadata`.
  - The domain type has no JSON tags, so field names use PascalCase instead of snake_case.
- `domainmap_contract-register`:
  - `workspace_id`, `id`, `name`, and `interface_fqn` (all required).
  - `metadata` (optional): Free `map[string]string`, for example `"severity"`, `"owner"`, or `"docs-url"`.
  - Returns `{id}`.
  - Fields `rule`, `source`, `target`, and `direction` do not exist. A `Contract` defines one interface to satisfy, not a dependency rule between modules.

## domainmap-entities-example

```
# Re-analyze the whole workspace (entity-enrich is an alias of analyze)
domainmap_entity-enrich workspace_id="UKAR"

# Re-analyze only Go in type_check mode (required for domainmap_implementors)
domainmap_entity-enrich workspace_id="UKAR" language="go" mode="type_check"

# Register a contract: CardRepository is an interface that must have an implementor
domainmap_contract-register workspace_id="UKAR" id="c-card-repo" name="CardRepository interface contract" interface_fqn="ukar-core/internal/domain/kanban.CardRepository" metadata={"owner":"kanban-team"}
# Returns: {id: "c-card-repo"}

# List registered contracts
domainmap_contract-list workspace_id="UKAR"
# Returns: {contracts: [{ID:"c-card-repo", Name:"CardRepository interface contract", InterfaceFQN:"...", WorkspaceID:"UKAR", Metadata:{"owner":"kanban-team"}}]}
```

## domainmap-entities-errors

- Empty `workspace_id` on `domainmap_entity-enrich`, `domainmap_contract-list`, or `domainmap_contract-register`: HTTP 400.
- Empty `id`, `name`, or `interface_fqn` on `domainmap_contract-register`: HTTP 400 `"workspace_id, id, name and interface_fqn are required"`.
- Workspace with no contracts on `domainmap_contract-list`: Returns `{contracts: []}` (or `null`, depending on the repository). This is not an error.

## domainmap-entities-antipatterns

- Do not expect `domainmap_entity-enrich` to edit metadata for one entity. It reprocesses the whole workspace as an alias of `domainmap.analyze`.
- Do not invent schema parameters to annotate one entity with a tag, owner, or description. The domain map does not support that capability.
- Do not confuse `Contract` or `contract-register` with a layer dependency rule such as "domain does not import infra".
- `Contract` states only that an interface FQN exists and needs an implementor. `domainmap_conformance-check` evaluates layer rules separately.
