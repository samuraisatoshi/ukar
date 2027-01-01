---
title: "formal-spec - Analyze and validate TLA+ formal specs in ukar-code"
domain: tools
tags: [formal-spec, tla, specification, validation, analysis, ukar-code]
related_tools: [formal-spec_analyze, formal-spec_report, formal-spec_validate, formal-spec_tlc-run, formal-spec_tlc-status, formal-spec_verify-scaffold, formal-spec_verify-drift]
search_phrases:
  - how to analyze a TLA+ formal specification for a card in Ukar
  - how to validate a TLA+ spec against the current implementation
  - how to run tlc-rs model checking on a workspace spec
  - how to scaffold verification specs and detect drift
  - when Ukar requires a TLA+ spec for a card
---

## formal-spec

The `formal-spec.*` tools store a small formal-spec record, check TLA+ syntax, run `tlc-rs` model checking, and detect verification drift.
- `formal-spec.analyze` checks that the record has a title, constraints, and properties.
- `formal-spec.validate` checks that each constraint names a defined property.
- `formal-spec.report` returns a summary of the record.
- `formal-spec.tlc-run` and `formal-spec.tlc-status` run `tlc-rs` asynchronously against a `.tla` spec and optional `.cfg` file inside the active workspace.
- `formal-spec.verify-scaffold` creates a `VerificationSpec` bound to `HEAD` and SHA-256 hashes of `covered_files`.
- `formal-spec.verify-drift` checks stored verification specs against current files and records drift in the ontology.
- `formal-spec.proptest-scaffold` generates `SpecTrace.tla`, `SpecTrace.cfg`, adapter contract, and a starter property test (`rapid`, `fast-check`, or `proptest`).
- `formal-spec.conformance-verify` validates `trace.jsonl` via sandboxed `tlc-rs`, runs a 1-step negative trace mutation, enforces coverage > 0% on `covered_files`, checks spec weakening, and signs a SHA-256 `VerificationAttestation`.

When `id` contains an inline TLA+ module (starting with `----`), `analyze` and `validate` run a `tlc-rs` parse check only.
For full model checking with a `.cfg` file, run `formal-spec.tlc-run`.
All `tlc-rs` calls require the `tlc-rs` binary. Without it, the tools return HTTP 424 with install instructions.

## formal-spec-parameters

`analyze`, `validate`, and `report` accept:
- `id`: String identifier or inline TLA+ module.
- `title`: Spec title string.
- `constraints`: Array of constraint strings.
- `properties`: Array of property strings.
- `status`: `draft`, `validated`, or `rejected`.

`analyze` and `report` require `title`.
`validate` requires `title` or `spec`.
The inline module text is read from `id`, never from `spec`.
The module header must match `---- MODULE name ----` (maximum 1 MiB).

`formal-spec.tlc-run` accepts:
- `spec_path`: Path to a `.tla` file inside the active workspace root.
- `config_path`: Optional path to a `.cfg` file inside the active workspace root.
- `timeout_seconds`: Optional timeout clamped to `[10, 1800]` seconds (default `600`).

`formal-spec.verify-scaffold` accepts `workspace_id`, `id`, `card_id`, `title`, `engine`, `covered_files`, `invariants`, and `persist`.
`formal-spec.verify-drift` accepts `workspace_id` and either `spec_id` or `card_id`.
`formal-spec.proptest-scaffold` accepts `workspace_id`, `id`, `card_id`, `spec_module`, `language` (`go`|`ts`|`rust`), `actions`, `invariants`, `covered_files`, and `persist`.
`formal-spec.conformance-verify` accepts `workspace_id`, `spec_id`, `spec_path`, `trace_spec_path`, `trace_config_path`, `trace_path`, `coverage_path` or `coverage_pct_by_file`, `covered_files`, `invariants`, `prev_spec_tla`, and `timeout_seconds`.

## formal-spec-example

```text
# Check record structure (no engine required)
formal-spec.validate id="CD-1" title="Gate" constraints=["Gate holds"] properties=["Gate"]
# -> {"id":"CD-1","valid":true}

# Run full model checking on a workspace spec
formal-spec.tlc-run spec_path="spec/Gate.tla" config_path="spec/Gate.cfg" timeout_seconds=120
# -> 202 {"job_id":"tlc-123456","status":"running","engine":{"name":"tlc-rs","version":"0.10.1","sha256":"..."}}

# Poll the async model-checking job
formal-spec.tlc-status job_id="tlc-123456"
# -> {"job_id":"tlc-123456","status":"done","valid":true,"result_class":"ok","output":"...","error":"","duration_ms":420}

# Scaffold a verification spec bound to covered files
formal-spec.verify-scaffold id="vs-gate" card_id="CD-1" title="Gate Spec" engine="tlc-rs" covered_files=["internal/domain/kanban/gate.go"] invariants=["NoSelfWaive"] persist=true
# -> {"spec":{...},"spock_stub":"..."}

# Check drift for a card
formal-spec.verify-drift card_id="CD-1"
# -> {"card_id":"CD-1","has_drift":false,"reports":[...]}
```

## formal-spec-errors

- `analyze` and `report` return 400 without `title`.
- `validate` returns 400 without `title` and `spec`.
- Missing, old, or broken `tlc-rs` returns 424 with the reason, install text, and `UKAR_TLC_RS_BIN`.
- `formal-spec.tlc-run` returns 400 when `spec_path` or `config_path` escapes the active workspace root or uses the wrong extension.
- `tlc-rs` exit codes map to result classes: `5` = `quality_weak`, `6` = `ontology_gap`, `7` = `inductive_fail`, `11` = `deadlock`, `12` = `invariant`, `13` = `temporal`.
- A module over 1 MiB, signal kill, or parse timeout (15 seconds) returns 500 with details in the core log.

## formal-spec-antipatterns

- Do not expect `validate` or `analyze` to detect invariant violations. They run syntax and semantic checks only. Use `formal-spec.tlc-run` for model checking.
- Do not put the inline module in `spec`. The tools read it from `id`.
- Do not treat 424 as a bad spec. Install `tlc-rs` or set `UKAR_TLC_RS_BIN`.
- Do not use `validate` as a substitute for tests or drift checks.
