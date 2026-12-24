---
title: "azure-board - Configure Azure DevOps boards, comments, and test plans"
domain: tools
tags: [azure, board, comment, testplan, testrun, devops, ado, ukar-infra]
related_tools: [azure-board-setup, azure-board-field-map, azure-board-column-list, azure-comment-add, azure-comment-list, azure-comment-resolve, azure-comment-delete, azure-testplan-create, azure-testplan-list, azure-testcase-list, azure-testrun-create, azure-testrun-update]
search_phrases:
  - configure Azure DevOps board with Ukar
  - add or list comments on Azure DevOps work items
  - create and run test plans in Azure DevOps with Ukar
  - map board fields or list Azure DevOps columns
  - record test results in Azure DevOps test runs
  - resolve or delete comments on Azure DevOps work items
---

## azure-board

These tools manage boards, comments, and test plans in Azure DevOps (ADO).

### Board
- `azure-board-setup` creates or updates the ADO board with Ukar columns: `backlog`, `grooming`, `ready`, `doing`, `review`, `tested`, `closed`.
- `azure-board-field-map` returns the mapping between ADO fields (for example, `System.State`) and Ukar kanban fields.
- `azure-board-column-list` lists current board columns with column IDs and mappings.

### Comments
- `azure-comment-add workItemId=<id> text="<text>"` adds a comment to a work item.
- `azure-comment-list workItemId=<id>` lists comments on a work item.
- `azure-comment-resolve workItemId=<id> commentId=<cid>` marks a comment as resolved.
- `azure-comment-delete workItemId=<id> commentId=<cid>` deletes a comment.

### Test plans and runs
- `azure-testplan-create name="<name>"` creates a test plan.
- `azure-testplan-list` lists test plans in the project.
- `azure-testcase-list planId=<id>` lists test cases in a test plan.
- `azure-testrun-create planId=<id> name="<name>"` creates a test run.
- `azure-testrun-update run_id=<id> state="<state>"` updates the run state (`InProgress|Completed|Aborted`).

## azure-board-parameters

- `azure-board-setup`: no required parameters. Optional `project` uses the workspace setting.
- `azure-board-field-map`: no required parameters.
- `azure-board-column-list`: no required parameters. Optional `board` sets the board name (default `Kanban Board`).
- `azure-comment-add`: requires `workItemId` and `text`.
- `azure-comment-list`: requires `workItemId`.
- `azure-comment-resolve`: requires `workItemId` and `commentId`.
- `azure-comment-delete`: requires `workItemId` and `commentId`.
- `azure-testplan-create`: requires `name`. Optional parameters: `areaPath` and `iteration`.
- `azure-testplan-list`: no required parameters. Optional `active` filters by active status (boolean).
- `azure-testcase-list`: requires `planId`. Optional `suiteId` filters by suite.
- `azure-testrun-create`: requires `planId` and `name`. Optional `testCaseIds` accepts a list.
- `azure-testrun-update`: requires `run_id` and `state`. Optional `comment` adds notes.

## azure-board-example

```text
# Configure ADO board with Ukar columns
azure-board-setup
# Creates or updates: Backlog -> Grooming -> Ready -> Doing -> Review -> Tested -> Closed

# List columns and mappings
azure-board-column-list
# Returns: [{column:"Doing", ado_state:"Active", ukar_status:"doing"}, ...]

# Add comment to work item
azure-comment-add workItemId=1086 text="Created and reindexed oracle guide azure-pr.md"

# List comments
azure-comment-list workItemId=1086

# Resolve review comment
azure-comment-resolve workItemId=1086 commentId=5

# Create test plan for release
azure-testplan-create name="EP-109 Oracle Guides - Acceptance Tests"

# Create and run test run
azure-testrun-create planId=12 name="Run 1 - smoke tests"
azure-testrun-update run_id=8 state="Completed" comment="All guides validated via oracle.reindex"
```

Example output from `azure-testplan-create`: `{planId:12, url:"https://dev.azure.com/..."}`.

## azure-board-errors

- `azure-board-setup` without a configured ADO org returns 422 `"ADO org not configured, set AZURE_DEVOPS_ORG"`.
- `azure-comment-add` with a missing `workItemId` returns 404.
- `azure-comment-resolve` on a resolved comment returns 422.
- `azure-comment-delete` without author or admin permission returns 403.
- `azure-testplan-create` with a duplicate `name` returns 409 `"test plan name already exists"`.
- `azure-testrun-update` with an invalid `state` returns 422.
- `azure-testcase-list` with a missing `planId` returns 404.

## azure-board-antipatterns

- Do not run `azure-board-setup` on a production ADO board before you check `azure-board-column-list`. Setup can reorder or delete custom columns.
- Do not delete review comments with `azure-comment-delete`. Use `azure-comment-resolve` instead to keep the audit history.
- Do not create empty test plans without test cases. An empty test plan gives no traceability.
- Do not set `state="Aborted"` on `azure-testrun-update` to bypass failures. Aborting discards results. Use `Completed` with a failure comment instead.
