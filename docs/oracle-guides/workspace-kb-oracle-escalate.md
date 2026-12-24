title: "workspace.kb-oracle-escalate - promote a published KB entry into a real oracle guide"
namespace: oracle
domain: tools
tags: [workspace, kb, oracle, escalate, guide, semantic-link]
related_tools: [workspace.kb-oracle-escalate, workspace.kb-publish, workspace.kb-search, kanban.sprint-close]
search_phrases:
  - "how do I promote a KB entry into an oracle guide"
  - "workspace.kb-oracle-escalate gate confidence success_count"
  - "already_escalated 409 kb entry"
  - "CONTRADICTS warning oracle guide escalation"
  - "kanban.sprint-close escalation_candidates qa_ask"

## workspace-kb-oracle-escalate
`workspace.kb-oracle-escalate` promotes a published KB entry to a real oracle guide file at `docs/oracle-guides/<slug>.md`. It builds `<slug>` from the entry `problem` text. It indexes the file in the oracle RAG namespace. It writes `oracle_guide_path` on the KB entry and creates an `ESCALATED_TO` semantic link.

This tool is the only path that writes an oracle guide from a KB entry. `kanban.sprint-close` runs a scan (`CD-KB-ORACLE-AUTOESCALATE`) with the same gate rules and reports candidates via `qa_ask`. It never calls `workspace.kb-oracle-escalate` automatically. Escalation always needs this explicit call.

## workspace-kb-oracle-escalate-parameters
| Parameter | Type | Required | Description |
|---|---|---|---|
| `kb_id` | string | **yes** | ID of the KB entry to escalate. |
| `workspace_id` | string | **yes** | Workspace that owns the entry. |

The server checks these gate rules in order before it writes the file:
1. Entry `Status` equals `published`.
2. `Confidence >= 0.80` (`kb.OracleEscalationMinConfidence`).
3. `SuccessCount >= 2` (`kb.OracleEscalationMinSuccessCount`).
4. `NeedsReview` equals `false`.

`kanban.sprint-close` uses the same constants, so both scans stay consistent.

## workspace-kb-oracle-escalate-example
```bash
curl -X POST http://127.0.0.1:6583/tools/workspace.kb-oracle-escalate \
  -H "Content-Type: application/json" \
  -d '{"kb_id":"kb-123","workspace_id":"UKAR"}'
# -> 200 {"oracle_guide_path":"docs/oracle-guides/some-slug.md","rag_indexed":true,"semantic_link_id":"link-1"}
```
The response includes a non-fatal `warning` field when a `CONTRADICTS` semantic link connects this KB entry to another oracle guide. Review both guides before you trust either one.

## workspace-kb-oracle-escalate-errors
| Condition | HTTP Status | Message |
|---|---|---|
| `kb_id` or `workspace_id` missing | 400 Bad Request | `"kb_id and workspace_id are required"` |
| Entry not `published` | 422 Unprocessable Entity | `"entry must be published before escalation"` |
| `Confidence` below threshold | 422 Unprocessable Entity | `"confidence %.2f < %.2f required for escalation"` |
| `SuccessCount` below threshold | 422 Unprocessable Entity | `"success_count %d < %d required for escalation"` |
| Entry has `NeedsReview` flag | 422 Unprocessable Entity | `"entry flagged needs_review — resolve before escalation"` |
| Already escalated and guide file exists on disk | 409 Conflict | `"already_escalated: <path>"` |
| Filesystem, RAG, or store failure | 500 Internal Server Error | error text |

## workspace-kb-oracle-escalate-antipatterns
- **Do not assume `kanban.sprint-close` escalates entries automatically.** The `escalation_candidates` count only lists qualifying entries sent to a human via `qa_ask`. Call this tool explicitly after human approval.
- **Do not delete `oracle_guide_path` manually after a 409 `already_escalated` error.** If someone deleted the guide file on disk, call this tool again. It detects the missing file and clears the stale path automatically.
- **Do not ignore a non-empty `warning` field.** A `CONTRADICTS` link shows that another oracle guide conflicts with this entry. Reconcile both guides to protect oracle search quality.
- **Do not treat confidence or success-count thresholds as request parameters.** They are fixed constants (`kb.OracleEscalationMinConfidence` and `kb.OracleEscalationMinSuccessCount`).

<!-- Provenance: Go source internal/infra/httpapi/kanban/kb_oracle_escalate.go; TypeScript source ukar-mcp/src/tools/workspace_kb.ts -->
