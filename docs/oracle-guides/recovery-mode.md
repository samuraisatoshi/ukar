---
title: "recovery-mode — recovery mode, tool-advisor, and event-workflow in Ukar"
domain: tools
tags: [recovery, tool-advisor, event-workflow, guardrails, bypass, ukar-infra]
related_tools: [recovery-mode_activate, recovery-mode_deactivate, recovery-mode_status, tool-advisor, event-workflow_show, event-workflow_session-spec, event-workflow_diff, event-workflow_subscription-add, event-workflow_topic-add, event-workflow_validate]
search_phrases:
  - how to activate recovery mode in Ukar to bypass guardrails
  - how to deactivate Ukar recovery mode after an intervention
  - how to check if recovery mode is active in Ukar
  - which tool to use for a specific task in Ukar
  - how to configure and validate event workflows in Ukar
  - how to add topics or subscriptions to an event workflow
---

## recovery-mode

These tools cover emergency recovery mode, tool selection advice, and event workflows. `recovery-mode_activate` turns on recovery mode with an audit trail and bypasses kanban-gate guardrails (same as `UKAR_RECOVERY_MODE=1`). `recovery-mode_deactivate` turns it off and restores guardrails. `recovery-mode_status` returns the current state, start time, and reason. `tool-advisor` takes a natural-language intent and recommends an MCP tool with an example call. `event-workflow_show` prints a workflow definition. `event-workflow_session-spec` returns the active session event spec. `event-workflow_diff` compares the current definition with the previous version. `event-workflow_subscription-add` adds an event subscription. `event-workflow_topic-add` registers a topic. `event-workflow_validate` checks schemas, handlers, and cycles.

## recovery-mode-parameters

`recovery-mode_activate` requires `workspaceId` and `reason`. It accepts optional `duration_minutes` to turn off automatically (default: no expiration). `recovery-mode_deactivate` and `recovery-mode_status` require `workspaceId`. `tool-advisor` requires `workspaceId` and `intent` (natural-language string). `event-workflow_show`, `event-workflow_diff`, and `event-workflow_validate` require `workspaceId` and `name`. `event-workflow_session-spec` requires `workspaceId`. `event-workflow_subscription-add` requires `workspaceId`, `name`, `topic`, and `handler`. `event-workflow_topic-add` requires `workspaceId`, `name`, `topic`, and `schema` (JSON Schema).

## recovery-mode-example

```text
# Check recovery mode status
recovery-mode_status workspaceId="UKAR"
# Returns: {active: false}

# Activate recovery mode during an incident
recovery-mode_activate workspaceId="UKAR" reason="Guardrail blocking emergency migration script — CD-1090" duration_minutes=30

# Deactivate after the fix
recovery-mode_deactivate workspaceId="UKAR"

# Ask tool advisor
tool-advisor workspaceId="UKAR" intent="search Obsidian vault files by content"
# Returns: {tool:"vault_search", example:"vault_search query=\"<term>\"", reasoning:"vault_search indexes and searches semantic vault content"}

# Show an event workflow definition
event-workflow_show workspaceId="UKAR" name="card-lifecycle"

# Validate a workflow
event-workflow_validate workspaceId="UKAR" name="card-lifecycle"
# Returns: {valid: true, warnings: []}

# Add a new topic
event-workflow_topic-add workspaceId="UKAR" name="card-lifecycle" topic="card.closed" schema={"card_id":"string","closed_at":"string"}

# Add a subscription to the topic
event-workflow_subscription-add workspaceId="UKAR" name="card-lifecycle" topic="card.closed" handler="oracle-reindex"
```

## recovery-mode-errors

`recovery-mode_activate` without `reason` returns 400. `recovery-mode_deactivate` when inactive returns 422 with `recovery mode is not active`. `recovery-mode_activate` when already active returns 422 with `already in recovery mode`. `tool-advisor` with empty `intent` returns 400. `event-workflow_subscription-add` with an unknown `topic` returns 422 with `topic not found, register with event-workflow_topic-add first`. `event-workflow_validate` with handler cycles returns `{valid: false, cycles: [...]}` with no HTTP error. `event-workflow_diff` with no previous version returns 404 with `no previous version`.

## recovery-mode-antipatterns

Never leave recovery mode active without `duration_minutes`. It bypasses guardrails and must stay temporary and audited. Do not use `recovery-mode_activate` to avoid fixing the root cause of a blocked card. Use `tool-advisor` when you are unsure which tool fits, instead of guessing parameters. Do not add event-workflow subscriptions before you run `event-workflow_validate`. Inconsistent handlers cause silent event loops.
