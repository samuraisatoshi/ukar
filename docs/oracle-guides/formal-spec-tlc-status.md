title: "formal-spec.tlc-status - Poll status of an async TLC model-checking job"
namespace: oracle
domain: tools
tags: [formal-spec, tlc, status, async, model-checking]
related_tools: [formal-spec.tlc-status, formal-spec.tlc-run]
search_phrases:
  - "How to check the status of a formal-spec.tlc-run job"
  - "Get TLC model-checking result by job_id"
  - "Poll formal spec TLC job for completion and validation"

## formal-spec-tlc-status

`formal-spec.tlc-status` is an HTTP POST endpoint that accepts a JSON payload with a `job_id` from `formal-spec.tlc-run`.
It reads an in-memory map of asynchronous model-checking jobs and returns the current job state:
- `status`: `running`, `done`, or `failed`.
- `valid`: Boolean indicating whether the spec passed.
- `output`: Tail of `tlc-rs` console output (up to 64 KB).
- `error`: Error message string.
- `duration_ms`: Elapsed run time in milliseconds.

When the job finishes, the response also includes:
- `result_class`: Exit code label (`ok`, `invariant`, `temporal`, `deadlock`, `assert`, `assume_false`, `eval_error`, `spec_error`, `cfg_error`, `refused`, `limit`, `defect`, `usage_error`, or `other`).
- `engine`: Binary `name`, `version`, and `sha256`.

A violation returns `status: "failed"`, `valid: false`, and the violation type in `result_class`.
`valid` becomes `true` only on exit code 0 with the success line on its own line.

## formal-spec-tlc-status-parameters
| Name | Type | Required | Description |
|---|---|---|---|
| `job_id` | string | yes | Identifier returned by `formal-spec.tlc-run`. Cannot be empty. |

## formal-spec-tlc-status-example

**Request**

```bash
curl -X POST http://localhost:6583/tools/formal-spec.tlc-status \
  -H "Content-Type: application/json" \
  -d '{"job_id":"tlc-1712345678901234567"}'
```

**Possible responses**

*Job still running (no `result_class` yet)*

```json
{"job_id": "tlc-1712345678901234567", "status": "running", "valid": false, "output": "", "error": "", "duration_ms": 0}
```

*Job completed with no error found*

```json
{"job_id": "tlc-1712345678901234567", "status": "done", "valid": true, "result_class": "ok",
 "engine": {"name": "tlc-rs", "version": "0.3.0", "sha256": "..."},
 "output": "Model checking completed. No error has been found.\n...", "error": "", "duration_ms": 12543}
```

*Job found a violation (exit code 12)*

```json
{"job_id": "tlc-1712345678901234567", "status": "failed", "valid": false, "result_class": "invariant",
 "engine": {"name": "tlc-rs", "version": "0.3.0", "sha256": "..."},
 "output": "Error: Invariant ClockRule is violated.\n...", "error": "tlc-rs exit 12: invariant", "duration_ms": 640}
```

*Job stopped by the time limit*

```json
{"job_id": "tlc-1712345678901234567", "status": "failed", "valid": false, "result_class": "limit",
 "output": "...", "error": "tlc timed out after 10m0s", "duration_ms": 600000}
```

## formal-spec-tlc-status-errors
| Condition | HTTP status | Message |
|---|---|---|
| `job_id` absent or empty | 400 Bad Request | `"job_id is required"` |
| `job_id` absent from the server job map | 404 Not Found | `"job not found"` |
| Malformed JSON payload | 400 Bad Request | Error from `httputil.DecodeJSON`. |

## formal-spec-tlc-status-antipatterns

- **Poll too often:** Wait at least 5 seconds between polls, or use backoff. Real runs take minutes.
- **Read `valid` while `status` is `running`:** The tool sets `valid` only when the job finishes. While running, it stays `false`.
- **Read `status: failed` as an engine error:** Violations also return `failed`. Check `result_class`: `invariant`, `deadlock`, and `temporal` indicate spec bugs; `spec_error` indicates a parse error.
- **Read `limit` as a verdict:** The run hit a time, memory, or output limit before finishing the model check.
- **Reuse a pruned `job_id`:** The core deletes finished jobs older than 24 hours. A pruned ID returns 404.
- **Send extra fields:** The handler reads only `job_id`.
