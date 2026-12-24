title: "skillforge.candidate-* — Skill candidate detection, review, and human-gated promotion (4 tools) (agent digest)"
domain: tools
related_tools: [skillforge.candidate-list, skillforge.candidate-get, skillforge.candidate-promote, skillforge.candidate-reject]
tags: [skillforge, candidate, list, get, promote, reject, mcp, http, promotion]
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

`status` is an optional string. It filters candidates by domain `CandidateStatus` enum values. If you omit `status`, the service returns candidates of all statuses.

## skillforge-candidate-list-example

```bash
curl -X POST http://<host>/tools/skillforge.candidate-list \
  -H "Content-Type: application/json" \
  -d '{"status":"draft"}'
```

Response (`200 OK`): a JSON array of matching `skillforge.SkillCandidate` objects, or all candidates when you omit `status`.

## skillforge-candidate-list-errors

- `skillforge.ErrCandidateNotFound` returns 404 Not Found.
- `skillforge.ErrCandidateNotReady`, `skillforge.ErrInvalidTransition`, `skillforgeapp.ErrPromotionRequiresHumanConfirmation`, and `skillforgeapp.ErrCommandAlreadyExists` return 422 Unprocessable Entity.
- Unexpected errors return 500 Internal Server Error.
- Invalid JSON request body returns 400 Bad Request.

## skillforge-candidate-list-antipatterns

- The endpoint accepts only `POST` requests.
- Omitting the JSON payload returns 400 from the JSON decoder.
- Using a wrong field name (such as `candidate_id` instead of `status`) causes the decoder to ignore the key and return an unfiltered list.

## skillforge-candidate-get

`skillforge.candidate-get` handles `POST /tools/skillforge.candidate-get`. It accepts JSON with `candidate_id`, checks presence, calls `SkillforgeSvc.Get`, and returns `skillforge.SkillCandidate` JSON with HTTP 200.

## skillforge-candidate-get-parameters

`candidate_id` is a required string that identifies the skill candidate. An empty or missing value returns `400 Bad Request` with `"candidate_id is required"`.

## skillforge-candidate-get-example

```bash
curl -X POST http://<host>/tools/skillforge.candidate-get \
  -H "Content-Type: application/json" \
  -d '{"candidate_id":"abc123"}'
```

Response `200 OK` returns the `skillforge.SkillCandidate` JSON. Missing ID returns 400 `"candidate_id is required"`. Unknown ID returns 404 `"candidate not found"`.

## skillforge-candidate-get-errors

- Missing or empty `candidate_id` returns 400 Bad Request.
- `skillforge.ErrCandidateNotFound` returns 404 Not Found.
- `skillforge.ErrCandidateNotReady`, `skillforge.ErrInvalidTransition`, `skillforgeapp.ErrPromotionRequiresHumanConfirmation`, and `skillforgeapp.ErrCommandAlreadyExists` return 422 Unprocessable Entity.
- Unexpected errors return 500 Internal Server Error.

## skillforge-candidate-get-antipatterns

- Do not send `GET`. The server does not route `GET` here.
- Do not omit `candidate_id`. No default exists, so the handler returns 400.
- Do not pass `by_human`. Only `-promote` uses that flag.

## skillforge-candidate-promote

`skillforge.candidate-promote` forwards a promotion request to `skillforgeapp.PromotionService` with `candidate_id` (string) and `by_human` (boolean).

The HTTP layer sets no defaults. A missing `by_human` decodes to `false`, and the service rejects it.

The handler checks `candidate_id`, calls `Svc.Promote(ctx, candidateID, byHuman)`, and returns the updated `SkillCandidate`. The application service enforces human confirmation and readiness guardrails by reading the Store directly.

## skillforge-candidate-promote-parameters

- `candidate_id`: required string. Missing or empty value returns 400 Bad Request.
- `by_human`: optional boolean, defaults to `false`. Omitting it causes rejection.

## skillforge-candidate-promote-example

```bash
curl -X POST http://<host>/tools/skillforge.candidate-promote \
  -H "Content-Type: application/json" \
  -d '{"candidate_id":"abc123","by_human":true}'
```

Response `200 OK` returns the updated `SkillCandidate`. Missing `candidate_id` returns 400. `by_human:false` or missing value returns 422.

## skillforge-candidate-promote-errors

- Missing or empty `candidate_id` returns 400 Bad Request.
- `skillforge.ErrCandidateNotFound` returns 404 Not Found.
- Unready candidate, missing human confirmation, or slug collision returns 422 Unprocessable Entity.
- Unexpected errors return 500 Internal Server Error.

## skillforge-candidate-promote-antipatterns

- Do not omit `by_human` or send `false`. The service returns 422. Send `"by_human": true` only with genuine human confirmation.
- Do not expect success when a live command file already uses the slug. The service returns 422 instead of overwriting it.
- Do not treat a staging file or note as authority. The service always reads the candidate from the Store.

## skillforge-candidate-reject

`skillforge.candidate-reject` handles `POST /tools/skillforge.candidate-reject`. It reads `candidate_id`, calls `SkillforgeSvc.Reject`, and returns the updated `SkillCandidate`. It changes status only, performs no file I/O, and does not use `by_human`.

## skillforge-candidate-reject-parameters

`candidate_id` is a required string. A missing or empty value returns 400 with `"candidate_id is required"`.

## skillforge-candidate-reject-example

```bash
curl -X POST http://<host>/tools/skillforge.candidate-reject \
  -H "Content-Type: application/json" \
  -d '{"candidate_id":"c12345"}'
```

Response `200 OK` returns the updated `SkillCandidate` after rejection.

## skillforge-candidate-reject-errors

- Missing or empty `candidate_id` returns 400 Bad Request.
- Unknown candidate returns 404 Not Found.
- Domain guardrail violation returns 422 Unprocessable Entity.
- Unexpected errors return 500 Internal Server Error.

## skillforge-candidate-reject-antipatterns

- Do not omit `candidate_id`. The handler returns 400.
- Do not expect file system changes. Reject updates only status.
- Do not pass `by_human`. Only `-promote` uses that flag.
