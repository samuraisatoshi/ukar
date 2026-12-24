title: "formal-spec.tlc-run - Run the tlc-rs model checker asynchronously"
namespace: oracle
domain: tools
tags: [tlc, tlc-rs, model-checker, formal-spec, async, validation]
related_tools: [formal-spec.tlc-run, formal-spec.tlc-status, formal-spec.validate, formal-spec.analyze, rag.vault-reindex]
search_phrases:
  - "run the model checker on a TLA spec asynchronously"
  - "how to submit a formal-spec.tlc-run job and get the result"
  - "poll formal-spec.tlc-status for the model checker outcome"
  - "tlc-rs install and UKAR_TLC_RS_BIN"
  - "formal-spec.tlc-run answers 424 engine not available"
  - "does Ukar need Java for TLA+ model checking"

## formal-spec-tlc-run
`formal-spec.tlc-run` runs the `tlc-rs` model checker on a `.tla` spec and an optional `.cfg` file.
`tlc-rs` is a Rust port of TLC 2.19 and needs no Java runtime.
The tool reads the binary path from `UKAR_TLC_RS_BIN` first, then searches `PATH`.
The version must be 0.3.0 or later.
`ukar-core` rejects older versions and tells you to run `brew upgrade tlc-rs`.
Install `tlc-rs` with `brew install samuraisatoshi/tap/tlc-rs` on macOS or Linux. No Windows build exists.

The tool starts the run in a background goroutine and returns `202` with `job_id`, `status`, and `engine` (name, version, and sha256).
Poll `formal-spec.tlc-status` to get the result.
The handler checks all paths against the repository root and blocks symlink escapes.
The default timeout is 10 minutes, the limit is 30 minutes, and at most two runs execute together.
The child process receives a clean environment and runs with `--tlcrs-max-time`, `--tlcrs-max-output`, and `--tlcrs-max-memory` (8 GiB).

## formal-spec-tlc-run-parameters
| Parameter | Type | Required | Description |
|---|---|---|---|
| `spec_path` | string | yes | Path to the `.tla` file, relative to or inside the repository root. Returns `400` if absent. |
| `config_path` | string | no | Path to the `.cfg` file with the same rules. If absent, `tlc-rs` reads `<Spec>.cfg` in the spec directory. |
| `timeout_seconds` | integer | no | Seconds before the run stops. Default is `600`. Clamps values above `1800` to `1800` and below `10` to `10`. |

## formal-spec-tlc-run-example
```bash
# Submit a run on a repository spec
curl -X POST http://127.0.0.1:6583/tools/formal-spec.tlc-run \
  -d '{"spec_path": "obsidian-vault/13-Formal-Specs/CD-669/spec.tla",
       "config_path": "obsidian-vault/13-Formal-Specs/CD-669/spec.cfg"}'
# -> 202 {"job_id":"tlc-7841203958201","status":"running",
#         "engine":{"name":"tlc-rs","version":"0.3.0","sha256":"..."}}

# Poll for the result
curl -X POST http://127.0.0.1:6583/tools/formal-spec.tlc-status \
  -d '{"job_id":"tlc-7841203958201"}'
# -> 200 {"status":"done","valid":true,"result_class":"ok",
#         "output":"... tlc-rs console output (tail, capped at 64KB) ...",
#         "error":"","duration_ms":987,"engine":{...}}

# Install the engine when the call returns 424
brew install samuraisatoshi/tap/tlc-rs
```

## formal-spec-tlc-run-errors
| Condition | HTTP status | Message |
|---|---|---|
| `spec_path` absent or empty | 400 | `spec_path is required` |
| `spec_path` fails the path check | 400 | `invalid spec_path: <details>` |
| `spec_path` file does not exist | 400 | `invalid spec_path: not found: <path>` |
| `config_path` fails the path check or does not exist | 400 | `invalid config_path: <details>` |
| `tlc-rs` absent, older than 0.3.0, or broken | 424 | `model checker engine is not available: <reason>` with install instructions and env var name |
| `job_id` absent in a status request | 400 | `job_id is required` |
| Unknown `job_id` in a status request | 404 | `job not found` |

## formal-spec-tlc-run-antipatterns
- **Treat the endpoint as synchronous:** It always returns `202` with `status: running`. Get the verdict from `formal-spec.tlc-status`.
- **Confuse it with `formal-spec.validate` or `formal-spec.analyze`:** Those parse an inline module only. They run no model check and read no `.cfg` file.
- **Read a `424` as a bad spec:** `424` means the engine is unavailable. Install `tlc-rs` or set `UKAR_TLC_RS_BIN`.
- **Set `timeout_seconds` above 1800:** The handler clamps the value to 1800 without returning an error.
- **Pass paths outside the repository (`../` or escaping symlinks):** The handler rejects them before starting a run.
- **Expect Java overrides (`UserModuleOverride`):** `tlc-rs` has no JVM and returns result class `refused`.
- **Poll too often:** Real runs take minutes. Wait at least 1 to 2 seconds between polls.
