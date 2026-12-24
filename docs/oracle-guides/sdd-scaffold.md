---
title: "sdd-scaffold — generate code, spec, and test scaffolding via SDD"
domain: tools
tags: [sdd, scaffold, code, spec, test, tla, ukar-code]
related_tools: [sdd_code-scaffold, sdd_spec-scaffold, sdd_test-scaffold]
search_phrases:
  - how to generate Go or TypeScript code scaffold for a card
  - how to create an SDD spec automatically for a module or function
  - how to generate a test file from an existing SDD spec
  - when to use sdd_code-scaffold vs sdd_spec-scaffold in Ukar
  - how SDD generates folder and file structure for implementation
---

## sdd-scaffold

SDD (Software Design Document) scaffold generates code, spec, and test files from a card contract.

- `sdd_code-scaffold card_id="CD-XXX"` creates Go or TypeScript implementation skeletons from the card summary and acceptance criteria. It creates files with structs, interfaces, and function stubs with TODO markers.
- `sdd_spec-scaffold card_id="CD-XXX"` creates a formal SDD spec file at `docs/sdd/<card_id>.md`. The spec contains objective, domain, input and output contracts, invariants, and postconditions.
- `sdd_test-scaffold card_id="CD-XXX"` creates a test file (`_test.go` or `.test.ts`) with table-driven cases from the card acceptance criteria.

All three commands are idempotent. A second run updates marked code blocks and keeps manual edits.

## sdd-scaffold-parameters

All three tools return `{files_created: [...], files_updated: [...]}`.

- `sdd_code-scaffold`:
  - `card_id`: required string.
  - `language`: optional string (`go` default, `typescript`).
  - `output_path`: optional string. Default comes from `domainmap`.
- `sdd_spec-scaffold`:
  - `card_id`: required string.
  - `output_path`: optional string. Default is `docs/sdd/<card_id>.md`.
- `sdd_test-scaffold`:
  - `card_id`: required string.
  - `spec_path`: optional string. Uses `docs/sdd/<card_id>.md` if it exists.
  - `output_path`: optional string.

## sdd-scaffold-example

```
# Generate implementation scaffold for CD-1082
sdd_code-scaffold card_id="CD-1082"
# Returns: {files_created: ["internal/oracle/scaffold.go"], files_updated: []}

# Generate formal spec
sdd_spec-scaffold card_id="CD-1082"
# Returns: {files_created: ["docs/sdd/CD-1082.md"], files_updated: []}

# Generate tests from the spec
sdd_test-scaffold card_id="CD-1082"
# Returns: {files_created: ["internal/oracle/scaffold_test.go"], files_updated: []}

# Run again after manual edits (safe merge)
sdd_code-scaffold card_id="CD-1082"
# Returns: {files_created: [], files_updated: ["internal/oracle/scaffold.go"]}
```

## sdd-scaffold-errors

- `sdd_code-scaffold` without `card_id` returns 400.
- A missing card returns 404.
- A card without `description` or `ac` returns 422 `"insufficient card metadata for scaffold"`.
- `sdd_spec-scaffold` without complete grooming returns 422 `"card not groomed"`.
- `sdd_test-scaffold` without an SDD spec and without acceptance criteria returns 422.
- An `output_path` outside the workspace root returns 400 `"path outside workspace"`.
- A file conflict with manual content outside TODO markers returns 409 and keeps the manual content.

## sdd-scaffold-antipatterns

- Do not use `sdd_code-scaffold` as a final implementation. It creates stubs with TODO markers. Do not commit unresolved TODO markers.
- Do not run `sdd_test-scaffold` before you define a spec or acceptance criteria. Otherwise, the tool creates empty tests with no value.
- Do not delete scaffold files to recreate them. Run the command again instead. The merge keeps manual code and updates only marked blocks.
- Do not use SDD scaffold for documentation cards or Oracle guides. Use it only for code implementation.
