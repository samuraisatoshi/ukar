title: "runbookforge.candidate-* + discover: Ad-hoc operation auto-capture, human-gated promotion, discovery (5 tools)"
namespace: oracle
domain: tools
tags: [runbookforge, candidate, list, get, promote, reject, discover, mcp, http, promotion, runbook, auto-capture]
related_tools: [runbookforge.candidate-list, runbookforge.candidate-get, runbookforge.candidate-promote, runbookforge.candidate-reject, runbookforge.discover]
search_phrases:
  - "How do I list runbook candidates captured from repeated ad-hoc operations?"
  - "How do I promote a runbook candidate into a workspace-reusable runbook?"
  - "runbookforge candidate promotion requires by_human confirmation"
  - "How do I discover if a runbook already exists for an operation?"
  - "How does runbookforge capture native Bash operations like python heredoc or adb probe?"
  - "runbookforge vs skillforge difference"

## runbookforge-candidate-list
`runbookforge.candidate-list` (`POST /tools/runbookforge.candidate-list`) lists captured runbook candidates. `runbookforge` is the runbook twin of `skillforge` (`EP-RUNBOOK-AUTOCAPTURE`). A two-stage detector records large inline operations after two runs. Examples include python or node heredocs and `-c` or `-e` one-liners. Stage 1 hashes the exact secret-free signature. Stage 2 optionally runs a local embedding and `granite4.1:3b` fuzzy merge. A human later promotes the candidate into a `workspace-reusable` runbook. Capture collects operations from `system_bash` (in-process) and native Claude Code `Bash` through internal `runbookforge.observe`. A global `PostToolUse` hook resolves `cwd` to a workspace and discards outside operations. The handler resolves the workspace from `X-Ukar-Workspace`, then the body, then the boot workspace. It calls `List` and returns a JSON array with HTTP 200.

## runbookforge-candidate-list-parameters
| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `workspace_id` | string | optional | Target workspace. Defaults to `X-Ukar-Workspace` header or boot workspace. |
| `status` | string | optional | Filter by `runbookforge.CandidateStatus` (`draft`, `promoted`, `rejected`). Omit for all statuses. |

## runbookforge-candidate-list-example
```bash
curl -X POST http://127.0.0.1:6583/tools/runbookforge.candidate-list \
  -H "Content-Type: application/json" \
  -d '{"status":"draft"}'
```

## runbookforge-candidate-list-errors
When no candidate matches, the handler returns HTTP 200 with `[]`, never 404. Malformed JSON returns 400. An unexpected store failure returns 500. The handler does not validate `status` against the enum. An unknown status matches zero candidates.

## runbookforge-candidate-list-antipatterns
Do not use `GET`. The route accepts only `POST`. Do not expect a candidate after one run. Creation requires `reuse_count>=2`. Do not treat candidates as live runbooks. Candidates stay drafts until human promotion.

## runbookforge-candidate-get
`runbookforge.candidate-get` (`POST /tools/runbookforge.candidate-get`) returns one candidate by ID with optional `workspace_id`. It checks that `candidate_id` is present, calls `Get`, and returns `runbookforge.RunbookCandidate` with HTTP 200. A missing ID returns 400. An unknown ID returns 404.

## runbookforge-candidate-get-parameters
| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `workspace_id` | string | optional | Target workspace (header or boot fallback). |
| `candidate_id` | string | **Yes** | Candidate ID to read. Missing or empty returns 400. Unknown returns 404. |

## runbookforge-candidate-get-example
```bash
curl -X POST http://127.0.0.1:6583/tools/runbookforge.candidate-get \
  -H "Content-Type: application/json" \
  -d '{"candidate_id":"<id>"}'
```

## runbookforge-candidate-get-errors
Missing or empty `candidate_id` returns 400 (`candidate_id is required`). An ID absent from the workspace returns 404 (`ErrCandidateNotFound`). Any other failure returns 500.

## runbookforge-candidate-get-antipatterns
Do not fetch by `op_skeleton` text. The tool keys only on `candidate_id`. Do not treat `op_skeleton` as runnable verbatim. It is a secret-free, placeholder-normalized template for review, not direct execution.

## runbookforge-candidate-promote
`runbookforge.candidate-promote` (`POST /tools/runbookforge.candidate-promote`) enforces human-gated promotion. It requires explicit `by_human: true`. It reloads the candidate from the store and checks `reuse_count>=2` and status `draft`. It registers a `workspace-reusable` runbook through `runbook.register`. The single step carries the secret-free `op_skeleton` with `Target=local` and `Confirm=true`. A human parameterizes it later. No code path registers a runbook without explicit human confirmation. Detector false positives never create live runbooks.

## runbookforge-candidate-promote-parameters
| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `workspace_id` | string | optional | Target workspace (header or boot fallback). |
| `candidate_id` | string | **Yes** | Candidate ID to promote. Missing returns 400. |
| `by_human` | boolean | **Yes** | Must equal `true`. Missing or `false` returns 422. Send `true` only after real human confirmation. |

## runbookforge-candidate-promote-example
```bash
curl -X POST http://127.0.0.1:6583/tools/runbookforge.candidate-promote \
  -H "Content-Type: application/json" \
  -d '{"candidate_id":"<id>","by_human":true}'
```

## runbookforge-candidate-promote-errors
Missing or `false` `by_human` returns 422 (`ErrPromotionRequiresHumanConfirmation`). A candidate with `reuse_count` below 2 or non-`draft` status returns 422 (`ErrCandidateNotReady` or `ErrInvalidTransition`). An unknown ID returns 404. Registration failure returns 500.

## runbookforge-candidate-promote-antipatterns
Do not send `by_human: true` from automation without a real human decision. It is an authorization gate, not a formality. Do not expect the registered runbook to run as-is. A human must parameterize placeholders (`<ADDR>`, `<N>`, `<STR>`, `<V>`, `<TOK>`) first. Do not promote rejected or already promoted candidates. Only `draft` candidates with `reuse_count>=2` qualify.

## runbookforge-candidate-reject
`runbookforge.candidate-reject` (`POST /tools/runbookforge.candidate-reject`) moves a `draft` candidate to `rejected`. It changes status only, with no runbook side effects, and blocks future promotion. It requires `candidate_id` and accepts optional `workspace_id`. On success, it returns the updated candidate with HTTP 200.

## runbookforge-candidate-reject-parameters
| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `workspace_id` | string | optional | Target workspace (header or boot fallback). |
| `candidate_id` | string | **Yes** | Candidate ID to reject. Missing returns 400. |

## runbookforge-candidate-reject-example
```bash
curl -X POST http://127.0.0.1:6583/tools/runbookforge.candidate-reject \
  -H "Content-Type: application/json" \
  -d '{"candidate_id":"<id>"}'
```

## runbookforge-candidate-reject-errors
Missing `candidate_id` returns 400. Unknown ID returns 404. Rejecting a non-draft candidate returns 422 (`ErrInvalidTransition`). Any other failure returns 500.

## runbookforge-candidate-reject-antipatterns
Do not use reject as delete. It only changes status to `rejected` and keeps the row and reuse history. Do not reject a candidate to reset it for re-promotion. Rejection is permanent for that candidate. Future repeats start a new candidate.

## runbookforge-discover
`runbookforge.discover` (`POST /tools/runbookforge.discover`) checks whether a runbook exists before you run an ad-hoc operation. It normalizes `intended_op` to the same secret-free skeleton used during capture. It searches promoted runbooks in the `runbook` vector namespace with local `embeddinggemma`. It returns the closest matches so you can reuse a high-scoring runbook.

## runbookforge-discover-parameters
| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `workspace_id` | string | optional | Target workspace (header or boot fallback). |
| `intended_op` | string | **Yes** | Operation you plan to run. Missing returns 400. Normalized before search. |
| `k` | integer | optional | Maximum hits to return (default 5). |

## runbookforge-discover-example
```bash
curl -X POST http://127.0.0.1:6583/tools/runbookforge.discover \
  -H "Content-Type: application/json" \
  -d '{"intended_op":"python3 - <<EOF\\nscan ports on a host\\nEOF"}'
```

## runbookforge-discover-errors
Missing `intended_op` returns 400. An empty normalized skeleton returns `[]`. When the embedder or vector store is unavailable, the handler returns 500 or an empty result. Discovery is advisory and never blocks work.

## runbookforge-discover-antipatterns
Do not rewrite an ephemeral heredoc without calling `discover` first. Call `discover` to reuse an existing runbook. Do not confuse `runbookforge` with `skillforge`. `skillforge` promotes repeated KB procedures into command templates with `$ARGUMENTS`. `runbookforge` promotes repeated ad-hoc shell operations into `workspace-reusable` runbooks of shell steps.
