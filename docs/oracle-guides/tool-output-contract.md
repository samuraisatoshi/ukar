---
title: "tool-output-contract — receipt and reference: the answer format of Ukar tools, budgets, ref_read, profile, dedupe and telemetry"
domain: governance
tags: [tool-output, receipt, reference, ref_read, token-budget, dedupe, telemetry, profile, lean, legacy]
related_tools: [ref_read, file_read, file_search, rag_oracle-search, domainmap_rag-search, cardtask_move, cardtask_validate, file_edit-lines]
search_phrases:
  - why did the Ukar tool return only a receipt and not the object
  - how to read the rest of a cut result or a ref
  - what does truncated true total how cursor mean
  - what does unchanged same_as_call mean in an answer
  - how to ask for the full result full true max_chars
  - how to switch off the output policy UKAR_TOOL_PROFILE legacy UKAR_TOOL_POLICY off
  - how to read the tool-output telemetry jsonl and the budget report
---

## tool-output-contract

Every Ukar tool returns a receipt or a reference. It never returns the full payload by default. Wire contract v1 adds these parameters to handlers: `format` (`receipt`, `brief`, or `full`), `if_hash` or `if_rev`, `fields`, `full`, `max_chars`, and `cursor`.

The core HTTP API keeps `full` as default, so the web UI and HTTP callers stay unchanged. The `ukar-mcp` proxy sets lean defaults when the caller omits `format` and `full:true`. It sets `format=receipt` for mutations and `format=brief` for get, list, search, and read calls.

A receipt has the shape `{ok,id,status|n,rev}`. It does not repeat inputs or stored objects. A brief read always includes a `hash` or a `rev`.

## tool-output-classes

Each tool belongs to one class: `mutation`, `get`, `list`, `search`, `read`, `exec`, `other`, or `raw`. `ukar-mcp/tool-budgets.json` defines the token budget for each class. One token equals the serialized JSON character length divided by 4.

Default budgets:

- Receipt: 60 tokens.
- Get: 300 tokens.
- List: 25 rows.
- Search: 10 hits.
- Read: 120 lines.
- Any default result: 1,500 tokens.
- Error: 400 tokens.

Class `mutation` uses an explicit list of 22 kanban/cardtask tools and file write tools. A mutation verb alone maps to class `other`. Class `raw` (`inbox`, `session`, `bash`, `pty`, `handoff`, `rag_snippet`, `ref_read`) never truncates and never dedupes.

The proxy preserves result shapes from core. It cuts a receipt only when it exceeds 1,500 tokens. Before cutting, the proxy stores the full text via `POST /tools/ref.put`. The cut result contains `{"truncated":true,"total":<tokens>,"ref":"<ref>","how":"call ref_read with this ref for the rest"}`. If `ref.put` fails, the proxy skips cutting and records `ref_failed` in telemetry.

An error above 400 tokens returns its prefix and a ref. The proxy log records only tool name, byte size, and sha256.

When a cut shortens an array, the result adds `<key>_total` and `<key>_shown` beside it (for example, `env_vars_total: 139`, `env_vars_shown: 8`). Top-level lists wrap into `items` with `items_total` and `items_shown`. Check these counts before treating a cut list as complete.

## tool-output-references

Ukar stores large payloads (command output, oracle chunks, long text) once. The response returns `ref:<kind>:<id>`, size, and opening lines. Valid kinds are `art`, `cardtask`, `card`, `file`, and `oracle`. A file ref names a path and optional range: `ref:file:<path>#L<a>-<b>`.

`ref_read` accepts `ref`, `offset` (lines, default 0), and `limit` (lines, default 120, max 400). It calls `POST /tools/ref.read`. Each ref scopes to one workspace and expires after 24 hours.

Call `ref_read` to read the rest of a cut result. Do not repeat the call with `full=true`. An explicit `limit` on a read tool raises the cap to 400 lines. `max_chars` and `full=true` return content up to that cap.

Brief answers drop fields, and each dropped field offers a recovery path:

- Cardtask brief: includes `contract_ref` and optional `report_ref`.
- Card brief: includes `criteria_ref` and, past 240 chars, `description_ref`.
- File read brief: includes `next` for the next page; the last page omits `next`.
- Other dropped fields: pass `full=true`.

## tool-output-profile

`UKAR_TOOL_PROFILE` sets the profile once per MCP process. In default `auto` mode, the profile starts as `legacy`. Once a core response sends `X-Ukar-Wire: v1`, the next call switches to `lean`. If a response lacks that header, the profile returns to `legacy`. Explicit `lean` or `legacy` overrides auto-detection. Telemetry records the effective profile on every call.

`legacy` keeps old shapes with no injection, no cut, and no dedupe. `UKAR_TOOL_POLICY=off` turns the policy off as pure passthrough with no telemetry. An invalid value selects `legacy` and logs one line to stderr.

Only the 11 hot read and search tools expose `full`, `fresh`, `cursor`, and `max_chars`. Mutations add no extra parameters. On any internal policy exception, the proxy fails open and returns the core result unchanged.

## tool-output-dedupe

Dedupe applies only to `file_read` and `file_read-section` within one session. The proxy sends `if_hash` with the previous hash. It returns `{"unchanged":true,"same_as_call":<n>,"hash":"<h>"}` only when three conditions hold:

1. Core confirms the hash.
2. The identical earlier call sits within 10 calls.
3. The session epoch did not change.

No other tool returns a dedupe stub. Repeated searches always reach core because native edits and bash commands bypass the proxy.

The epoch lives in `UKAR_EPOCH_DIR/<sessionId>` (default `~/.ukar/session-epoch`). The SessionStart hook increments it. The call counter lives in `~/.ukar/session-calls/<sessionId>`. Each call appends one fixed record atomically. An uncertain position disables dedupe for that call.

Pass `fresh=true` after compaction or external writes to receive the full result.

## tool-output-telemetry

Each call appends one JSON line to `~/.ukar/telemetry/tool-output-<YYYYMMDD>.jsonl` (mode 0600). Fields: `ts`, `tool`, `class`, `profile`, `bytes`, `tokens`, `deduped`, `truncated`, `error`, `session`, and `ms`. No content or argument values appear. `UKAR_POLICY_HOME` overrides `~/.ukar`.

Run `node scripts/tool-output-report.mjs [--days N] [--top N]` to list top token tools, dedupe hits, cuts, and budget overruns. Run `node scripts/replay-token-savings.mjs <transcript.jsonl>` to estimate savings upper bounds on recorded sessions.

## tool-output-contract-antipatterns

- Do not repeat an identical search or read to recheck it. The stub confirms nothing changed.
- Do not pass `full=true` out of habit. Use `cursor`, `offset`/`limit`, or `ref_read`.
- Do not trust `unchanged: "unverified"` after a native edit. Pass `fresh=true`.
- Do not disable the policy to hide errors. Errors stay visible and cap at 400 tokens.
