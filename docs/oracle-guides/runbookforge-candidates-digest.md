title: "runbookforge.candidate-* + discover — Ad-hoc operation auto-capture, human-gated promotion, discovery (5 tools, agent digest)"
domain: tools
related_tools: [runbookforge.candidate-list, runbookforge.candidate-get, runbookforge.candidate-promote, runbookforge.candidate-reject, runbookforge.discover]
tags: [runbookforge, candidate, list, get, promote, reject, discover, mcp, http, promotion, runbook, auto-capture]
search_phrases:
  - "How do I list runbook candidates captured from repeated ad-hoc operations?"
  - "How do I promote a runbook candidate into a workspace-reusable runbook?"
  - "runbookforge candidate promotion requires by_human confirmation"
  - "How do I discover if a runbook already exists for an operation?"
  - "How does runbookforge capture native Bash operations like python heredoc or adb probe?"
  - "runbookforge vs skillforge difference"

## runbookforge-candidate-list

`runbookforge.candidate-list` (`POST /tools/runbookforge.candidate-list`) lists captured runbook candidates. `runbookforge` is the runbook twin of `skillforge` (`EP-RUNBOOK-AUTOCAPTURE`). When an agent repeats a large inline operation (such as a python or node heredoc or `-c`/`-e` one-liner), the detector records it. It hashes the exact secret-free signature first, then optionally merges candidates with local embeddings and `granite4.1:3b`. Capture collects from `system_bash` (in-process) and native Claude Code `Bash` via `runbookforge.observe`. A global `PostToolUse` hook resolves the working directory to a workspace and drops operations outside it. The handler resolves workspace from `X-Ukar-Workspace`, then the body, then boot. It returns a JSON array of candidates with HTTP 200.

## runbookforge-candidate-list-parameters

`workspace_id` is an optional string for the target workspace. If omitted, the handler uses `X-Ukar-Workspace` or the boot workspace. `status` is an optional string that filters by `runbookforge.CandidateStatus` (`draft`, `promoted`, `rejected`). Omit `status` to list all statuses.

## runbookforge-candidate-list-example

```bash
curl -X POST http://127.0.0.1:6583/tools/runbookforge.candidate-list \
  -H "Content-Type: application/json" \
  -d '{"status":"draft"}'
```

## runbookforge-candidate-list-errors

When no candidate matches, the API returns HTTP 200 with `[]`. It never returns 404 for an empty list. Malformed JSON returns 400. An unexpected store failure returns 500. The handler does not validate `status` against the enum. An unknown status simply matches zero rows.

## runbookforge-candidate-list-antipatterns

Do not use `GET`. The route accepts only `POST`. Do not expect a candidate after one run. Creation requires `reuse_count>=2`. Do not treat candidates as live runbooks. They remain drafts until a human promotes them.

## runbookforge-candidate-get

`runbookforge.candidate-get` (`POST /tools/runbookforge.candidate-get`) returns one candidate by ID, with optional `workspace_id`. It checks that `candidate_id` is present, calls `Get`, and returns `runbookforge.RunbookCandidate` with HTTP 200. Missing ID returns 400. Unknown ID returns 404.

## runbookforge-candidate-get-parameters

`workspace_id` is an optional string for the target workspace (header or boot fallback). `candidate_id` is a required string. A missing or empty value returns 400. An unknown ID returns 404.

## runbookforge-candidate-get-example

```bash
curl -X POST http://127.0.0.1:6583/tools/runbookforge.candidate-get \
  -H "Content-Type: application/json" \
  -d '{"candidate_id":"<id>"}'
```

## runbookforge-candidate-get-errors

Missing or empty `candidate_id` returns 400 (`candidate_id is required`). An ID absent from the workspace returns 404 (`ErrCandidateNotFound`). Any other failure returns 500.

## runbookforge-candidate-get-antipatterns

Do not query by `op_skeleton` text. The tool looks up candidates only by `candidate_id`. Do not run `op_skeleton` verbatim. It is a secret-free, placeholder-normalized template for review, not direct execution.

## runbookforge-candidate-promote

`runbookforge.candidate-promote` (`POST /tools/runbookforge.candidate-promote`) enforces human-gated promotion. It requires explicit `by_human: true`. It reloads the candidate from the store and checks `reuse_count>=2` and status `draft`. Then it registers a `workspace-reusable` runbook via `runbook.register`. That runbook has one step containing the secret-free skeleton with `Target` set to `local` and `Confirm` set to `true`. The human later parameterizes the placeholders. No code path registers a runbook without explicit human confirmation. Detector false positives never create live runbooks.

## runbookforge-candidate-promote-parameters

`candidate_id` is a required string. Omitting it returns 400. `by_human` is a required boolean that must equal `true`. A missing or `false` value returns 422. `workspace_id` is an optional string (header or boot fallback).

## runbookforge-candidate-promote-example

```bash
curl -X POST http://127.0.0.1:6583/tools/runbookforge.candidate-promote \
  -H "Content-Type: application/json" \
  -d '{"candidate_id":"<id>","by_human":true}'
```

## runbookforge-candidate-promote-errors

Missing or `false` `by_human` returns 422 (`ErrPromotionRequiresHumanConfirmation`). A candidate with `reuse_count` below 2 or status not equal to `draft` returns 422 (`ErrCandidateNotReady` or `ErrInvalidTransition`). An unknown ID returns 404. Registration failure returns 500.

## runbookforge-candidate-promote-antipatterns

Do not send `by_human: true` from automation without a real human decision. It is an authorization gate, not a formality. Do not expect the promoted runbook to run as-is. A human must parameterize placeholders (`<ADDR>`, `<N>`, `<STR>`, `<V>`, `<TOK>`) first. Do not promote rejected or already promoted candidates. Only `draft` candidates with `reuse_count>=2` qualify.

## runbookforge-candidate-reject

`runbookforge.candidate-reject` (`POST /tools/runbookforge.candidate-reject`) moves a `draft` candidate to `rejected`. It causes no runbook side effects and blocks future promotion. It requires `candidate_id`, accepts optional `workspace_id`, and returns the updated candidate with HTTP 200.

## runbookforge-candidate-reject-parameters

`workspace_id` is an optional string (header or boot fallback). `candidate_id` is a required string naming the candidate to reject. Omitting `candidate_id` returns 400.

## runbookforge-candidate-reject-example

```bash
curl -X POST http://127.0.0.1:6583/tools/runbookforge.candidate-reject \
  -H "Content-Type: application/json" \
  -d '{"candidate_id":"<id>"}'
```

## runbookforge-candidate-reject-errors

Missing `candidate_id` returns 400. Unknown ID returns 404. Rejecting a non-draft candidate returns 422 (`ErrInvalidTransition`). Any other failure returns 500.

## runbookforge-candidate-reject-antipatterns

Do not use reject as delete. It only sets status to `rejected` and keeps the row and reuse history. Do not reject a candidate to reset it. Rejection is permanent for that candidate. Future repeats create a new candidate.

## runbookforge-discover

`runbookforge.discover` (`POST /tools/runbookforge.discover`) checks for an existing runbook before you run an ad-hoc operation. It normalizes `intended_op` to the same secret-free skeleton used during capture. It searches promoted runbooks in the `runbook` vector namespace with local `embeddinggemma`. It returns the closest matches so you can reuse a high-scoring runbook instead of running inline code.

## runbookforge-discover-parameters

`workspace_id` is an optional string (header or boot fallback). `intended_op` is a required string naming the planned operation. Missing `intended_op` returns 400. The handler normalizes it before search. `k` is an optional integer limiting max results (default 5).

## runbookforge-discover-example

```bash
curl -X POST http://127.0.0.1:6583/tools/runbookforge.discover \
  -H "Content-Type: application/json" \
  -d '{"intended_op":"python3 - <<EOF\\nscan ports on a host\\nEOF"}'
```

## runbookforge-discover-errors

Missing `intended_op` returns 400. An empty normalized skeleton returns `[]`. If the embedder or vector store is unavailable, the call returns 500 or an empty result. Discovery is advisory and never blocks work.

## runbookforge-discover-antipatterns

Do not rewrite an ephemeral heredoc without calling `discover` first. Reuse an existing runbook when one matches. Do not confuse `runbookforge` with `skillforge`. `skillforge` promotes repeated KB procedures into command templates with `$ARGUMENTS`. `runbookforge` promotes repeated ad-hoc shell operations into `workspace-reusable` runbooks.
