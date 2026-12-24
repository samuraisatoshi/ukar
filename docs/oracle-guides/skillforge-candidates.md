title: "skillforge.candidate-* — Skill candidate detection, review, and human-gated promotion (4 tools)"
namespace: oracle
domain: tools
tags: [skillforge, candidate, list, get, promote, reject, mcp, http, promotion]
related_tools: [skillforge.candidate-list, skillforge.candidate-get, skillforge.candidate-promote, skillforge.candidate-reject]
search_phrases:
  - "How can I list skill candidates with a specific status?"
  - "How do I retrieve a skill candidate by its ID?"
  - "How do I promote a skill candidate with skillforge.candidate-promote?"
  - "How do I reject a skill candidate with Skillforge?"
  - "skillforge candidate promotion requires by_human confirmation"
  - "list get promote reject skill candidates via MCP"

## skillforge-candidate-list

`skillforge.candidate-list` handles `POST /tools/skillforge.candidate-list` requests. It accepts a JSON payload with an optional `status` field (`"draft"`, `"promoted"`, `"rejected"`).

The handler decodes the payload and forwards `status` (or an empty string) to `SkillforgeSvc.List`. It returns a JSON slice of `skillforge.SkillCandidate` objects with HTTP 200.

If the service returns an error, `skillforgeErr` maps domain or application sentinel errors to HTTP status codes.

## skillforge-candidate-list-parameters

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `status` | string | Optional | Filters candidates by `skillforge.CandidateStatus` enum values (`"draft"`, `"promoted"`, `"rejected"`). If omitted, returns all statuses. |

## skillforge-candidate-list-example

```bash
curl -X POST http://<host>/tools/skillforge.candidate-list \
  -H "Content-Type: application/json" \
  -d '{"status":"draft"}'
```

Response (`200 OK`): a JSON array of matching `skillforge.SkillCandidate` objects, or all candidates when you omit `status`.

## skillforge-candidate-list-errors

| Condition | HTTP Status |
|-----------|-------------|
| Service returns `skillforge.ErrCandidateNotFound` | 404 Not Found |
| `skillforge.ErrCandidateNotReady`, `skillforge.ErrInvalidTransition`, `skillforgeapp.ErrPromotionRequiresHumanConfirmation`, `skillforgeapp.ErrCommandAlreadyExists` | 422 Unprocessable Entity |
| Any other unexpected error | 500 Internal Server Error |
| JSON decoder fails on request body | 400 Bad Request |

## skillforge-candidate-list-antipatterns

- Do not use `GET`. The server registers this endpoint only for `POST`.
- Do not omit the JSON payload. An empty request returns 400 from the JSON decoder.
- Do not misspell the field name (for example, `candidate_id` instead of `status`). The decoder ignores unknown keys and returns an unfiltered list.

## skillforge-candidate-get

`skillforge.candidate-get` handles `POST /tools/skillforge.candidate-get`. It accepts JSON with `candidate_id`, checks presence, calls `SkillforgeSvc.Get`, and returns `skillforge.SkillCandidate` JSON with HTTP 200.

## skillforge-candidate-get-parameters

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `candidate_id` | string | Yes | Skill candidate ID. Missing or empty value returns 400 Bad Request `"candidate_id is required"`. |

## skillforge-candidate-get-example

```bash
curl -X POST http://<host>/tools/skillforge.candidate-get \
  -H "Content-Type: application/json" \
  -d '{"candidate_id":"abc123"}'
```

Response `200 OK` returns the `skillforge.SkillCandidate` JSON. Missing ID returns 400 `"candidate_id is required"`. Unknown ID returns 404 `"candidate not found"`.

## skillforge-candidate-get-errors

| Condition | HTTP Status |
|-----------|-------------|
| `candidate_id` missing or empty | 400 Bad Request |
| `skillforge.ErrCandidateNotFound` | 404 Not Found |
| `skillforge.ErrCandidateNotReady`, `skillforge.ErrInvalidTransition`, `skillforgeapp.ErrPromotionRequiresHumanConfirmation`, `skillforgeapp.ErrCommandAlreadyExists` | 422 Unprocessable Entity |
| Any other unexpected error | 500 Internal Server Error |

## skillforge-candidate-get-antipatterns

- Do not send `GET`. The server does not route `GET` here.
- Do not omit `candidate_id`. No default exists, so the handler returns 400.
- Do not pass `by_human`. Only `-promote` uses that flag.

## skillforge-candidate-promote

`skillforge.candidate-promote` forwards a promotion request to `skillforgeapp.PromotionService` with `candidate_id` (string) and `by_human` (boolean).

The HTTP layer sets no defaults. A missing `by_human` decodes to Go zero value (`false`), and the service rejects it.

The handler checks `candidate_id`, calls `Svc.Promote(ctx, candidateID, byHuman)`, and returns the updated `SkillCandidate`.

The application service enforces all domain guardrails: human confirmation, readiness (`ReuseCount>=2 && Status==draft`), and slug-collision check against live command paths. It always reads the Store directly and never trusts caller claims.

## skillforge-candidate-promote-parameters

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `candidate_id` | string | Yes | Missing or empty value returns 400 Bad Request. |
| `by_human` | boolean | No | Must be `true` to pass the promotion guardrail. Omitting it defaults to `false` and fails. |

## skillforge-candidate-promote-example

```bash
curl -X POST http://<host>/tools/skillforge.candidate-promote \
  -H "Content-Type: application/json" \
  -d '{"candidate_id":"abc123","by_human":true}'
```

Response `200 OK` returns the updated `SkillCandidate`. Missing `candidate_id` returns 400. `by_human:false` or missing value returns 422 (human confirmation required).

## skillforge-candidate-promote-errors

| Condition | HTTP Status |
|-----------|-------------|
| `candidate_id` missing or empty | 400 Bad Request |
| Candidate not found | 404 Not Found (`skillforge.ErrCandidateNotFound`) |
| Not ready, invalid transition, missing human confirmation, or slug collision | 422 Unprocessable Entity |
| Any other unexpected error | 500 Internal Server Error |

## skillforge-candidate-promote-antipatterns

- Do not omit `by_human` or send `false`. The service returns 422. Send `"by_human": true` only with genuine human confirmation.
- Do not expect success when a live command file already exists at that slug. The service returns 422 instead of overwriting it.
- Do not trust a staging file or note as authority. The service always reads the candidate from the Store.

## skillforge-candidate-reject

`skillforge.candidate-reject` handles `POST /tools/skillforge.candidate-reject`. It reads `candidate_id`, calls `SkillforgeSvc.Reject`, and returns the updated `SkillCandidate`. It changes status only, performs no file I/O, and does not use `by_human`.

## skillforge-candidate-reject-parameters

| Parameter | Type | Required | Behavior if missing |
|-----------|------|----------|---------------------|
| `candidate_id` | string | Yes | 400 Bad Request `"candidate_id is required"`. |

## skillforge-candidate-reject-example

```bash
curl -X POST http://<host>/tools/skillforge.candidate-reject \
  -H "Content-Type: application/json" \
  -d '{"candidate_id":"c12345"}'
```

Response `200 OK` returns the `SkillCandidate` after rejection.

## skillforge-candidate-reject-errors

| Condition | HTTP Status |
|-----------|-------------|
| `candidate_id` missing or empty | 400 Bad Request |
| Candidate not found | 404 Not Found |
| Domain guardrail violation | 422 Unprocessable Entity |
| Any other unexpected error | 500 Internal Server Error |

## skillforge-candidate-reject-antipatterns

- Do not omit `candidate_id`. The handler returns 400.
- Do not expect file system changes. Reject updates only status and performs no file I/O.
- Do not pass `by_human`. Only `-promote` uses that flag.

<!-- Provenance: Go source internal/infra/httpapi/skillforge/handlers.go; TypeScript source ukar-mcp/src/tools/skillforge.ts -->
