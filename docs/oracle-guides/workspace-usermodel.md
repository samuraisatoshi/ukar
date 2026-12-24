title: "workspace.user-model-* - Append-only user/workspace observation model: observe, list, reconcile, history, import (5 tools)"
namespace: oracle
domain: tools
tags: [user-model, usermodel, observation, workspace, reconcile, history, claude-memory, import]
related_tools: [workspace.user-model-observe, workspace.user-model-list, workspace.user-model-reconcile, workspace.user-model-history, workspace.user-model-import-claude-memory]
search_phrases:
  - "how to record a user observation in the workspace API"
  - "how to list active observations for a workspace by topic"
  - "how to reconcile conflicting observations for a topic"
  - "how can I retrieve the full observation history for a workspace topic"
  - "how can I import Claude Code project memory into a workspace"
  - "user model observe list reconcile history import claude memory"

## workspace-user-model-observe
`POST /tools/workspace.user-model-observe` registers one append-only observation (preference, correction, confirmation, or expertise) for a host inside a workspace. It calls `usermodelapp.UserModelService.Observe` and returns the created `Observation` as JSON.

The HTTP handler contains no business logic. `writeUserModelError` validates required fields and maps errors. The tool never overwrites an earlier observation on the same topic. Conflicting claims accumulate until `workspace.user-model-reconcile` runs.

## workspace-user-model-observe-parameters
| Parameter | Type | Required? | Behavior if missing/invalid |
|---|---|---|---|
| `workspace_id` | string | optional | Treated as global/cross-workspace when omitted. |
| `host_id` | string | **required** | Empty value returns `400` `"host_id is required"`. |
| `topic` | string | **required** | Missing value returns `usermodeldomain.ErrTopicRequired` (`400`). |
| `type` | string | **required** | Must match an `ObservationType` enum value; otherwise returns `ErrInvalidObservationType` (`400`). |
| `claim` | string | **required** | Missing value returns `ErrClaimRequired` (`400`). |
| `evidence` | string | optional | Passed through unchanged. |
| `confidence` | number (0-1) | optional | No HTTP-layer bounds check. Validate on the client. |

## workspace-user-model-observe-example
```bash
curl -X POST http://localhost:6583/tools/workspace.user-model-observe \
  -H "Content-Type: application/json" \
  -d '{"workspace_id":"ws-123","host_id":"host-456","topic":"user-preference","type":"preference","claim":"prefers dark mode","evidence":"clicked dark-mode toggle","confidence":0.92}'
```
`200 OK` returns the created `Observation` including its generated `id`. Missing `host_id` returns `400` `"host_id is required"`.

## workspace-user-model-observe-errors
| Condition | HTTP status |
|---|---|
| `host_id` empty or missing | 400 Bad Request |
| `ErrTopicRequired` / `ErrClaimRequired` / `ErrInvalidObservationType` | 400 Bad Request |
| Any other service error | 500 Internal Server Error |

## workspace-user-model-observe-antipatterns
- **Do not omit `host_id`.** Validation rejects the call before business logic runs.
- **Do not assume this endpoint reconciles automatically.** Conflicting claims stay side by side until `workspace.user-model-reconcile` runs.
- **Do not send `confidence` outside `0-1`.** The server skips bounds checks, so validate on the client.

## workspace-user-model-list
`POST /tools/workspace.user-model-list` returns all active (non-superseded) observations for a `(workspace_id, topic)` pair via `UserModelService.List`. It returns `{"observations": [...]}` or `{"observations": []}` when none exist.

## workspace-user-model-list-parameters
| Name | Type | Required | Notes |
|---|---|---|---|
| `workspace_id` | string | optional | Sends an empty string when omitted. |
| `topic` | string | **required** | Missing value returns `ErrTopicRequired`. |

## workspace-user-model-list-example
```bash
curl -X POST http://localhost:6583/tools/workspace.user-model-list \
  -H "Content-Type: application/json" \
  -d '{"workspace_id":"w123","topic":"security"}'
```
Returns `{"observations": [...]}`, or `{"observations": []}` when none exist.

## workspace-user-model-list-errors
| Condition | HTTP status |
|---|---|
| Missing/empty `topic` | 400 Bad Request (`ErrTopicRequired`) |
| Any other unexpected error | 500 Internal Server Error |

## workspace-user-model-list-antipatterns
- **Do not omit `topic`.** The service rejects calls without `topic`.
- **Do not confuse superseded and active observations.** This tool returns only active entries. Use `workspace.user-model-history` for the full trail.

## workspace-user-model-reconcile
`POST /tools/workspace.user-model-reconcile` evaluates all active observations for a `(workspace_id, topic)` pair. It uses a local LLM (`judge.Synthesize`) to pick one winner and marks all other entries `Superseded=true`.

`Store.WithTopicLock` (`SELECT ... FOR UPDATE` inside a `pgx.Tx`) serializes concurrent reconciles per topic without blocking other topics. The tool only selects among existing observations and never creates new ones.

## workspace-user-model-reconcile-parameters
| Name | Type | Required? | Description |
|---|---|---|---|
| `workspace_id` | string | optional | May be omitted. |
| `topic` | string | **required** | Empty value returns `ErrTopicRequired`. |

## workspace-user-model-reconcile-example
```bash
curl -X POST http://localhost:6583/tools/workspace.user-model-reconcile \
  -H "Content-Type: application/json" \
  -d '{"workspace_id":"ws-123","topic":"project-dependencies"}'
```
`200 OK` returns the winning `Observation`.

## workspace-user-model-reconcile-errors
| Condition | HTTP status |
|---|---|
| `ErrTopicRequired` | 400 Bad Request |
| `ErrNoObservations` (nothing to reconcile for that topic) | 404 Not Found |
| Any other unexpected error | 500 Internal Server Error |

## workspace-user-model-reconcile-antipatterns
- **Do not omit `topic`.** The server rejects the call with `400`.
- **Do not expect this endpoint to create or edit observations.** It only selects one winner among existing entries.
- **Do not pass an empty `workspace_id` when you want workspace scoping.** An empty value reconciles across all workspaces for that topic. Pass the real ID.

## workspace-user-model-history
`POST /tools/workspace.user-model-history` returns the full audit trail for a `(workspace_id, topic)` pair via `UserModelService.History`. It includes superseded observations, sorted oldest-first, in `{"observations": [...]}`.

## workspace-user-model-history-parameters
| Name | Type | Required | Notes |
|---|---|---|---|
| `workspace_id` | string | optional | Empty string when omitted; no HTTP-layer validation. |
| `topic` | string | **required** | Missing value returns `ErrTopicRequired` (`400`). |

## workspace-user-model-history-example
```bash
curl -X POST http://localhost:6583/tools/workspace.user-model-history \
  -H "Content-Type: application/json" \
  -d '{"workspace_id":"ws-123","topic":"deployment-status"}'
```
Returns `{"observations": [...]}` oldest-first, or `{"observations": []}` when none exist.

## workspace-user-model-history-errors
| Condition | HTTP status |
|---|---|
| Missing/empty `topic` | 400 Bad Request |
| Any other unexpected error | 500 Internal Server Error |

## workspace-user-model-history-antipatterns
- **Do not omit `topic`.** The service rejects calls without `topic`.
- **Do not assume newest-first order.** The service returns oldest-first deliberately. Sort on the client if you need newest-first.
- **Do not use `-history` when you need only active claims.** Use `-list` instead. `-history` includes superseded entries.

## workspace-user-model-import-claude-memory
`POST /tools/workspace.user-model-import-claude-memory` imports Claude Code project memory files into the user-model store in one shot. It reads `~/.claude/projects/<sanitized-project_dir>/memory/*.md`.

It parses real YAML frontmatter, maps `type` to `ObservationType` (for example `user` to `preference`, `feedback` to `correction`), and calls `UserModelService.ImportClaudeMemory`. The tool is read-only against source `.md` files and never changes them. Re-running skips files it already imported (idempotent).

## workspace-user-model-import-claude-memory-parameters
| Parameter | Type | Required? | Behavior if omitted/invalid |
|---|---|---|---|
| `workspace_id` | string | optional | Passed through unchanged. |
| `project_dir` | string | **required** | Empty value returns `400` `"project_dir is required"`. |
| `claude_home` | string | optional | Defaults to `$HOME/.claude` via `os.UserHomeDir()`. Failure returns `500` `"resolve home dir: <error>"`. |

## workspace-user-model-import-claude-memory-example
```bash
curl -X POST http://localhost:6583/tools/workspace.user-model-import-claude-memory \
  -H "Content-Type: application/json" \
  -d '{"workspace_id":"ws-1234","project_dir":"my-awesome-project"}'
```
`200 OK` returns the import summary with imported and skipped counts.

## workspace-user-model-import-claude-memory-errors
| Condition | HTTP status |
|---|---|
| `project_dir` missing or empty | 400 Bad Request |
| `os.UserHomeDir()` fails resolving default `claude_home` | 500 Internal Server Error |
| `ImportClaudeMemory` service error | 500 Internal Server Error |

## workspace-user-model-import-claude-memory-antipatterns
- **Do not omit `project_dir`.** The server rejects the call with `400`.
- **Do not expect writes back to source `.md` files.** The tool is strictly read-only against memory files.
- **Do not expect automatic creation of a missing `claude_home`.** Invalid paths return `500` from the service.
- **Do not expect duplicate observations on rerun.** The import is idempotent and skips files it already imported.

<!-- Provenance: Go source internal/infra/httpapi/workspace/usermodel.go; TypeScript source ukar-mcp/src/tools/workspace_usermodel.ts -->
