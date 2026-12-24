title: "skilltelemetry.record-invocation / skilltelemetry.efficacy-report — Skill-usage telemetry (EP-SKILL-USAGE-FEEDBACK)"
namespace: oracle
domain: tools
tags: [skilltelemetry, mcp, telemetry, hooks, efficacy, skill-usage]
related_tools: [skilltelemetry.record-invocation, skilltelemetry.efficacy-report]
search_phrases:
  - "How is a skill/command invocation recorded for telemetry?"
  - "How do I get a success-rate report per skill?"
  - "What happens on a host without Claude Code hooks — Source B fallback?"
  - "skilltelemetry_record-invocation vs skilltelemetry_efficacy-report"
  - "success_rate calculation for skill telemetry"

## skilltelemetry-mcp-report

Two `ukar-workspace` MCP tools back the `EP-SKILL-USAGE-FEEDBACK` reporting surface. Both are thin HTTP forwarders (`internal/infra/httpapi/workspace/skilltelemetry.go`) over `skilltelemetryapp.TelemetryService`:

- `skilltelemetry.record-invocation` (write side): saves a new invocation with `Outcome=unknown`.
- `skilltelemetry.efficacy-report` (read side): aggregates invocation outcomes by `skill_name` within a time window.

Lifecycle hooks from `CD-SKILLTELEMETRY-DOMAIN-HOOK` settle outcomes later, out of band. `ResolveByCard` records success when a card criterion passes. `ResolveByCardTask` records failure when cardtask validation rejects work. Neither MCP tool resolves outcomes directly.

### Write sources

Two sources can call `skilltelemetry.record-invocation`. Only Source A exists in code.

- **Source A (implemented, prioritized)**: `scripts/hooks/ukar-skill-telemetry.js`, a Claude Code `UserPromptSubmit` hook. It detects a `<command-name>` tag in the prompt and posts `skill_name` to `skilltelemetry.record-invocation`. It fails open: if `ukar-core` is offline, the workspace fails to resolve, or no command exists, it does nothing and never blocks the prompt. It leaves `card_id` and `card_task_id` empty because correlating slash commands with `doing` cards is unreliable (a separate git-log-correlation card covers that).
- **Source B (documented, not implemented by `CD-SKILLTELEMETRY-MCP-REPORT`)**: host-neutral fallback. Not all MCP hosts support `UserPromptSubmit` hooks. On a host without an equivalent hook, a host-neutral command (under `.ukar/commands`) must call `skilltelemetry_record-invocation` as its first step. This is an authoring rule for command bodies, not runtime code.

## skilltelemetry-mcp-report-parameters

### `skilltelemetry.record-invocation`

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `workspace_id` | string | Yes | Workspace that owns the invocation. |
| `skill_name` | string | Yes | Skill or command name. |
| `card_id` | string | Optional | Related card ID. If empty, the card hook never resolves it. |
| `card_task_id` | string | Optional | Related cardtask ID. If empty, the cardtask hook never resolves it. |

### `skilltelemetry.efficacy-report`

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `workspace_id` | string | Yes | Workspace to report. |
| `since` | string (RFC3339) | Optional | Window start. Overrides `window_days`. |
| `until` | string (RFC3339) | Optional | Window end. Defaults to now. |
| `window_days` | integer | Optional | Trailing N days. Ignored if you pass `since`. Defaults to 30 when you omit both. |

Formula: `success_rate = success / (success + failure)`. An invocation with `Outcome=unknown` counts in `total` but stays out of the denominator. It has no verdict yet, so it does not dilute the rate. `success_rate` equals `0` when zero invocations resolve in the window.

## skilltelemetry-mcp-report-example

```bash
curl -X POST http://127.0.0.1:6583/tools/skilltelemetry.record-invocation \
  -H "Content-Type: application/json" \
  -d '{"workspace_id": "UKAR", "skill_name": "start-card-ukar"}'
# {"id": "..."}

curl -X POST http://127.0.0.1:6583/tools/skilltelemetry.efficacy-report \
  -H "Content-Type: application/json" \
  -d '{"workspace_id": "UKAR", "window_days": 30}'
# {"skills": [{"skill_name": "start-card-ukar", "total": 12, "success": 9, "failure": 1, "success_rate": 0.9}]}
```

## skilltelemetry-mcp-report-errors

| Condition | HTTP Status | Response body |
|-----------|-------------|---------------|
| `workspace_id` or `skill_name` missing (`record-invocation`) | 400 Bad Request | `"workspace_id and skill_name are required"` |
| `workspace_id` missing (`efficacy-report`) | 400 Bad Request | `"workspace_id is required"` |
| `since` or `until` invalid RFC3339 | 400 Bad Request | `"since must be RFC3339"` / `"until must be RFC3339"` |
| `since` not before `until` | 400 Bad Request | `"since must be before until"` |
| Store failure | 500 Internal Server Error | Error message string |

## skilltelemetry-mcp-report-antipatterns

- Do not assume the hook resolves outcomes. `ukar-skill-telemetry.js` always writes `Outcome=unknown`. `CD-SKILLTELEMETRY-DOMAIN-HOOK` handles resolution separately.
- Do not guess `card_id` or `card_task_id` from `doing` cards. Multiple `doing` cards make guesses unreliable and mis-attribute telemetry. Leave both empty in the hook.
- Do not port a host-neutral command without the Source B first step. On hosts without a `UserPromptSubmit` hook, telemetry stops silently unless the command calls `skilltelemetry_record-invocation`.
- Do not divide by `total` instead of `success + failure`. Unresolved invocations are unmeasured, not failures. Dividing by `total` inflates the apparent failure rate.
