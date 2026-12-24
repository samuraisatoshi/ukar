title: "ICG W3 - assessment scheduling and gate tools"
domain: tools
search_phrases:
  - "icg assessment schedule gate list compliance evaluation"
  - "infrastructure control graph scheduled checks kanban gate"
  - "icg.assess-schedule icg.gate-list icg.gate-check"

## icg.assess-schedule

`icg.assess-schedule` schedules periodic ICG compliance evaluations for a workspace. It requires `workspaceId` (string) and `cron` (5-field Unix cron string). Optional `policyIds` (`[]string`) limits the check to specific policies. Optional `notify` (bool, default `false`) emits a workspace event on violations. It returns the created schedule with `id` and `nextRun`.

## icg.assess-schedule-parameters

- `workspaceId` (string, required).
- `cron` (string, required): 5-field cron expression (such as `"0 6 * * 1"` for Mondays at 06:00).
- `policyIds` (`[]string`, optional): limits evaluation. An empty list checks all active policies.
- `notify` (bool, optional): default `false`.
- Each workspace allows only one active schedule. A new call replaces the previous schedule.

## icg.assess-schedule-example

`icg.assess-schedule workspaceId="acme-api" cron="0 6 * * 1" notify=true policyIds=["require-ssl","no-public-bucket"]` schedules evaluations every Monday at 06:00 UTC. It returns `{id, workspaceId, cron, nextRun, policyIds, notify, active: true, created_at}`.

## icg.assess-schedule-errors

- Invalid `cron`: returns HTTP 422 `"invalid cron expression"`.
- Missing `workspaceId`: returns HTTP 404.
- Missing `policyId` in array: returns HTTP 422 `"policy not found: <id>"`.
- Database error: returns HTTP 500.

## icg.assess-schedule-antipatterns

Do not schedule intervals more frequent than hourly (`"* * * * *"`) on large workspaces. Full evaluations carry real database cost. Do not confuse `icg.assess-schedule` with `icg.compliance-eval`. The schedule only sets the timer. Set `notify=true` when the workspace uses Kanban, or violations stay invisible.

## icg.assess-status

`icg.assess-status` returns the assessment schedule state and the last automated run result for a workspace. It requires `workspaceId` (string). It returns `{schedule: {cron, nextRun, active}, lastRun: {ran_at, compliant, violation_count, duration_ms}}`. `lastRun` is `null` if no evaluation ran yet.

## icg.assess-status-parameters

- `workspaceId` (string, required).
- No other parameters apply.

## icg.assess-status-example

`icg.assess-status workspaceId="acme-api"` returns `{schedule: {cron: "0 6 * * 1", nextRun: "2026-07-14T06:00:00Z", active: true}, lastRun: {ran_at: "2026-07-07T06:01:12Z", compliant: false, violation_count: 2, duration_ms: 340}}`.

## icg.assess-status-errors

- Missing `workspaceId`: returns HTTP 404.
- No active schedule: returns HTTP 200 with `schedule=null` and `lastRun=null`.
- Database error: returns HTTP 500.

## icg.assess-status-antipatterns

Do not poll `icg.assess-status` to check manual evaluation results. Call `icg.compliance-eval` directly instead. Do not confuse `nextRun` (next scheduled run) with `lastRun` (last actual run).

## icg.gate-list

`icg.gate-list` returns ICG compliance gates for a workspace or Kanban card. It requires `workspaceId` (string). Optional `cardId` (string) filters gates for one card. Optional `status` (`open|passed|failed|skipped`) filters by state. It returns an array of `ICGGate`. Call it before moving a card to `review` or `doing`.

## icg.gate-list-parameters

- `workspaceId` (string, required).
- `cardId` (string, optional): filters gates for one card.
- `status` (string, optional): `open`, `passed`, `failed`, or `skipped`.
- Combined filters use AND logic. Results sort by `created_at` descending.

## icg.gate-list-example

`icg.gate-list workspaceId="acme-api" status="open"` returns all open gates in the workspace. `icg.gate-list workspaceId="acme-api" cardId="CD-1050"` returns gates and statuses for card `CD-1050`.

## icg.gate-list-errors

- Empty `workspaceId`: returns HTTP 400.
- Invalid `status`: returns HTTP 422.
- No gates: returns HTTP 200 with an empty array.
- Database error: returns HTTP 500.

## icg.gate-list-antipatterns

Do not use `icg.gate-list` instead of `icg.gate-check` to test if one gate blocks progress. `icg.gate-check` returns direct status. Do not ignore `status=open` gates when moving cards to `review`. Evaluate or explain every open gate.

## icg.gate-check

`icg.gate-check` checks the ICG compliance gate status for one Kanban card and finds active violations. It requires `workspaceId` (string) and `cardId` (string). It returns `{gateId, cardId, status: open|passed|failed|skipped, violations: [{entityId, policyId, severity}], evaluated_at}`. The Kanban FSM calls this automatically before certain transitions.

## icg.gate-check-parameters

- `workspaceId` (string, required).
- `cardId` (string, required): Kanban card ID (such as `"CD-1050"`).
- No filter parameters apply. The tool checks all active gates on the card.

## icg.gate-check-example

`icg.gate-check workspaceId="acme-api" cardId="CD-1050"` returns `{gateId: "gate-cd1050-icg", cardId: "CD-1050", status: "open", violations: [{entityId: "api-prod", policyId: "require-ssl", severity: "critical"}], evaluated_at: "2026-07-11T..."}`. Status `"passed"` means zero violations exist and the card can advance.

## icg.gate-check-errors

- Empty `workspaceId` or `cardId`: returns HTTP 400 `"workspaceId and cardId are required"`.
- Missing `workspaceId`: returns HTTP 404.
- Card with no ICG gate: returns HTTP 200 with `status: "passed"` and `violations: []`.
- Database error: returns HTTP 500.

## icg.gate-check-antipatterns

Do not replace full audits with `icg.gate-check`. It checks only one card, not the whole workspace. Use `icg.compliance-eval` for full audits. Do not confuse `status=skipped` with `passed`. Use `kanban_gate-skip` with a recorded reason to waive a gate.
