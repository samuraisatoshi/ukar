---
title: "domainmap-governance - interface conformance, gate, and domain map briefings in Ukar"
domain: tools
tags: [domainmap, governance, conformance, gate-check, baseline, context-brief, ignore-file, ukar-code]
related_tools: [domainmap_conformance-check, domainmap_gate-check, domainmap_baseline-report, domainmap_context-brief, domainmap_generate-ignore-file]
search_phrases:
  - how to check interface contract conformance in Ukar
  - difference between domainmap_conformance-check and domainmap_gate-check
  - how to compare the current snapshot against a baseline in the domain map
  - how to get a compact domain map summary for session context
  - how to generate .domain-and-rag-ignore to exclude paths from analysis
  - domainmap gate-check conformance baseline context-brief
---

## domainmap-governance

- `domainmap_conformance-check workspace_id="W"` evaluates all registered `Contract` entries (see `domainmap-entities.md`) against the workspace.
  It returns one `ConformanceResult` per rule and fails only on systemic errors, not on violations.
- `domainmap_gate-check workspace_id="W"` runs the exact same internal `Check`.
  It aggregates results into a single `passed` boolean that is `true` only when every check passes.
  It is a convenience wrapper over `conformance-check`, not a kanban card review gate. It accepts no `card_id`.
- `domainmap_baseline-report workspace_id="W" baseline_id="B"` compares the latest workspace snapshot with an existing snapshot for `baseline_id`.
  It returns entity and relation deltas. Both snapshots must already exist.
  `domainmap.analyze` and `domainmap.entity-enrich` create snapshots automatically; this tool does not create snapshots.
- `domainmap_context-brief workspace_id="W"` returns a compact summary with counts by kind and top packages.
  It costs less than a full query.
- `domainmap_generate-ignore-file workspace_id="W"` creates or overwrites `.domain-and-rag-ignore` in the workspace root.
  It detects the stack (Node, Go, Flutter, Gradle, Python, Rust, CMake) and merges directory patterns from `.gitignore`.

## domainmap-governance-parameters

- `domainmap_conformance-check`:
  - `workspace_id` (required). No filter exists (no `rules` parameter).
  - Returns `{results: [ConformanceResult]}`. Each item contains `{Rule, Passed, Violations: [{FQN, Message}], Error}`.
  - Field names use PascalCase because the domain type has no JSON tags.
  - The 5 production rules run in this order: `contract-has-implementor`, `ddd-layering`, `orphan-entity`, `unregistered-cloud-object`, `config-without-context`.
  - An empty `Error` means the rule ran.
  - A non-empty `Error` means the rule did not run. It includes the rule name and SQLSTATE, while `/tmp/ukar-core.log` stores the raw driver text.
  - In that case, `Passed` is `false` and the rule state is unknown, not clean. Other rules keep their results and the HTTP status is 200.
  - Database downtime, a closed context, or failure of all rules returns a non-200 request error.
- `domainmap_gate-check`:
  - `workspace_id` (required). No `card_id` parameter exists.
  - Returns `{passed: bool, results: [ConformanceResult]}` with the same result shape as `conformance-check`.
  - `results` is always present, even when `passed=false`. Any rule with a non-empty `Error` fails the gate.
- `domainmap_baseline-report`:
  - `workspace_id` and `baseline_id` (both required).
  - Returns `{EntityDelta, RelationDelta, Baseline: Snapshot, Current: Snapshot}` with PascalCase outer keys.
  - Inside `Snapshot`, keys use snake_case: `id`, `workspace_id`, `entity_count`, `relation_count`, `count_only`, `created_at`.
- `domainmap_context-brief`:
  - `workspace_id` (required).
  - Returns `{TotalEntities, EntityByKind: {<kind>: count}, TopPackages: [{Package, Count}], TotalRelations, RelationByKind: {<kind>: count}}`.
  - `TopPackages` contains the top 5 packages. All keys use PascalCase (no JSON tags).
- `domainmap_generate-ignore-file`:
  - `workspace_id` (required).
  - `root` (optional): Directory override. It must exist and resolve inside the analyze base or the workspace directory.
  - No `dry_run` parameter exists. Every call writes the file to disk.
  - Returns `{path, patterns, sources}`. Each `sources` entry identifies the origin: autodetected, `.gitignore`, or `canonical`.

## domainmap-governance-example

```
# Check conformance of all registered contracts
domainmap_conformance-check workspace_id="UKAR"
# Returns: {results:[{Rule:"CardRepository interface contract", Passed:true, Violations:null}]}

# Aggregate gate (true only if all contracts pass)
domainmap_gate-check workspace_id="UKAR"
# Returns: {passed:true, results:[...]}

# Compare current snapshot against an existing baseline
domainmap_baseline-report workspace_id="UKAR" baseline_id="a1b2c3d4-snapshot-id"
# Returns: {EntityDelta:12, RelationDelta:34, Baseline:{...}, Current:{...}}

# Compact briefing for session start
domainmap_context-brief workspace_id="UKAR"
# Returns: {TotalEntities:342, EntityByKind:{"class":120,"interface":40,...}, TopPackages:[{Package:"internal/app/kanban",Count:58},...], TotalRelations:891, RelationByKind:{...}}

# Create or overwrite .domain-and-rag-ignore (always writes, no dry_run)
domainmap_generate-ignore-file workspace_id="UKAR"
# Returns: {path:"/Users/.../ukar/.domain-and-rag-ignore", patterns:["node_modules","dist",".dart_tool",...], sources:{"node_modules":"canonical","dist":".gitignore",...}}
```

## domainmap-governance-errors

- Empty `workspace_id` on `domainmap_conformance-check`, `domainmap_gate-check`, `domainmap_context-brief`, or `domainmap_generate-ignore-file`: HTTP 400.
- Empty `workspace_id` or `baseline_id` on `domainmap_baseline-report`: HTTP 400 `"workspace_id and baseline_id are required"`.
- Missing current snapshot or unknown `baseline_id` on `domainmap_baseline-report`: Not-found error. The tool creates neither snapshot on demand.
- Workspace with no registered contracts on `domainmap_conformance-check` or `domainmap_gate-check`: Returns `results: []` or `{passed:true, results:[]}`. This counts as conformant, not an error.
- `root` outside the analyze base and workspace directory, or missing on disk, on `domainmap_generate-ignore-file`: HTTP 400 `"invalid or out-of-base root"`. The tool writes no file (CD-DOMAINMAP-ROOTS-HARDENING).

## domainmap-governance-antipatterns

- Do not treat `domainmap_gate-check` as a kanban card review gate. It accepts no `card_id` and only wraps `conformance-check` in a boolean.
- Do not expect `domainmap_baseline-report` to create a named baseline. Read an existing snapshot `id` with `domainmap_snapshot` first (see `domainmap-lifecycle.md`).
- Do not pass `dry_run` to `domainmap_generate-ignore-file`. The parameter does not exist, and every call overwrites the file.
- Do not confuse the output filename. It is `.domain-and-rag-ignore`, not `.domainmapignore`.
