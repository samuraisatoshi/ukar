---
title: "formal-spec - Analyze and validate TLA+ formal specs in ukar-code"
domain: tools
tags: [formal-spec, tla, specification, validation, analysis, ukar-code]
related_tools: [formal-spec_analyze, formal-spec_report, formal-spec_validate]
search_phrases:
  - how to analyze a TLA+ formal specification for a card in Ukar
  - how to validate a TLA+ spec against the current implementation
  - how to generate a formal specification coverage report
  - when Ukar requires a TLA+ spec for a card
  - how to use formal-spec to check system invariants
---

## formal-spec

The `formal-spec.*` tools store a small formal-spec record and check TLA+ text.
- `formal-spec.analyze` checks that the record has a title, constraints, and properties.
- `formal-spec.validate` checks that each constraint names a defined property.
- `formal-spec.report` returns a summary of the record.

When `id` contains an inline TLA+ module (starting with `----`), `analyze` and `validate` run a `tlc-rs` parse check.
That check verifies syntax and semantics only, with no model check.
For a full model check with a `.cfg` file, run `formal-spec.tlc-run`.
The parse check requires the `tlc-rs` binary. Without it, the tools return 424 with install instructions.

## formal-spec-parameters

All three tools accept:
- `id`: String identifier or inline TLA+ module.
- `title`: Spec title string.
- `constraints`: Array of constraint strings.
- `properties`: Array of property strings.
- `status`: `draft`, `validated`, or `rejected`.

`analyze` and `report` require `title`.
`validate` requires `title` or `spec`.
The tools read the inline module from `id`, never from `spec`.
The module header must match `---- MODULE name ----`, using letters, digits, and underscores for `name`.
The module text limit is 1 MiB.

## formal-spec-example

```
# Check record structure (no engine required)
formal-spec.validate id="CD-1" title="Gate" constraints=["Gate holds"] properties=["Gate"]
# -> {"id":"CD-1","valid":true}

# Check an inline TLA+ module with tlc-rs
formal-spec.validate id="---- MODULE good ----\nEXTENDS Naturals\nVARIABLE x\nInit == x = 0\n====\n" title="good"
# -> {"id":"---- MODULE good ----\nEXTE","valid":true}

# A syntax error returns valid=false and tlc-rs message lines
# -> {"valid":false,"errors":["***Parse Error***","Was expecting \"Expression or Instance\"", "..."]}

# analyze adds one line to suggestions (pass) or missing (fail)
# -> {"complete":true,"suggestions":["tlc-rs: the spec parses and passes the semantic check"]}
```

```
# Analyze a card TLA+ spec
formal-spec_analyze card_id="CD-1050"
# Returns:
# {
#   states_explored: 12450,
#   violations: [],
#   invariants_checked: ["TypeInvariant", "NoDoubleOpen", "SafeClose"],
#   duration_ms: 8320
# }

# Generate a coverage report
formal-spec_report card_id="CD-1050" format="markdown"
# Returns markdown with sections: Invariants Verified, Behaviors Covered, Gaps

# Validate a spec against the implementation
formal-spec_validate card_id="CD-1050"
# Returns:
# {
#   aligned: ["GateOpen", "GateClose"],
#   diverged: [{spec:"GateReopen", impl:"not found in code"}],
#   missing_in_spec: ["GateSkip"]
# }
```

## formal-spec-errors

- `analyze` and `report` return 400 without `title`.
- `validate` returns 400 without `title` and `spec`.
- An inline TLA+ module with a missing, old, or broken `tlc-rs` binary returns 424 with the reason, install text, and `UKAR_TLC_RS_BIN`.
- A module without a valid header returns `valid: false` instead of an HTTP error.
- A syntax or semantic error returns `valid: false` with `tlc-rs` lines in `errors` (up to 30 lines of 300 characters).
- A module over 1 MiB, a `tlc-rs` signal kill, or a parse timeout (15 seconds) returns 500 with details in the core log.

## formal-spec-antipatterns

- Do not expect `validate` or `analyze` to detect invariant violations. They run the parse check only. Use `formal-spec.tlc-run` for model checking.
- Do not put the inline module in `spec`. The tools read it from `id`.
- Do not treat 424 as a bad spec. It means `tlc-rs` is absent. Install `tlc-rs` or set `UKAR_TLC_RS_BIN`.
- Do not use `analyze` to model check a module without a `.cfg` file. It confirms only that the module parses.
- Do not use `validate` as a substitute for tests. It checks record structure and module syntax, not runtime behavior.
