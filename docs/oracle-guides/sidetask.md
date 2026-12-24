---
title: "sidetask domain guide"
namespace: oracle
tags: [sidetask, system-tasks, operational, decision-log, failure-analysis, workspace]
domain: workflows
related_tools: [sidetask-create, sidetask-close, sidetask-list, sidetask-get]
search_phrases:
  - sidetask system task operational decision log workspace categories
  - sidetask create close list get failure analysis search before act
  - sidetask vs kanban card when to use operational infra ops pattern
---

## sidetask-create

`sidetask-create` records a decision or plans a system task. It returns a `SideTask` with `id` (`ST-NNNN`), `workspace_id`, `status=open`, and `created_at`.

- Required parameters: `title`, `reason`, `action`, `expected_outcome`.
- Optional parameters: `category` (default `operational`), `decision` (required when `category` is not `operational`), `parent_card`, `epic_id`, `sprint_id`, `session_id`.
- Decision logs use `category` values `config`, `debug`, `governance`, `merge`, or `memory` with a `decision` value.
- System tasks use `category=operational` without `decision`.
- Product deliverable titles (such as `"implement X"`) return 422 `ErrProductDeliverable`.

## sidetask-close

`sidetask-close` closes a sidetask and returns `true` on success.

- Required parameters: `id` and `actual_outcome`. A sidetask without an outcome has no KB value.
- Optional parameters: `status` (`done`, `abandoned`, or `failed`; default `done`) and `failure_analysis`.
- Missing `actual_outcome` returns 400 `ErrEmptyActualOutcome`.
- Passing `status=open` returns 400 `ErrInvalidStatus`.
- For `status=failed`, fill `failure_analysis` with root cause and lessons for future sessions.

## sidetask-list

`sidetask-list` filters by the active workspace (`X-Ukar-Workspace` header) and returns `{tasks: [...], count: N}`.

- Optional filters: `status` (`open`, `done`, `abandoned`, `failed`), `category`, `parent_card`, `sprint_id`, `session_id`.
- Follow the search-before-act pattern. Run `sidetask-list category="operational" status="done"` before any non-trivial operation (reindex, restart, migration). Read `failure_analysis` from prior attempts to avoid repeating errors.

## sidetask-get

`sidetask-get id="ST-0018"` returns the full `SideTask` with all fields, including `failure_analysis`. The tool scopes queries by workspace. IDs from other workspaces return 404 (IDOR protection via `workspace_id` filter).

## system-tasks-pattern

Use a sidetask instead of a kanban card for:

- Infrastructure or ops work without product acceptance criteria (reindex, restart, migration).
- Traceable technical decisions without a feature.
- Debug or investigation notes for future reference.

Flow: run `sidetask-list` to find precedent. Read `failure_analysis` if found. Otherwise, run `sidetask-create`. Perform the work. Run `sidetask-close` with `actual_outcome` and `failure_analysis`.

Do not use a sidetask when the deliverable has verifiable acceptance criteria, requires review, or needs a scope doc.

## sidetask-vs-kanban

A sidetask is an operational log: what you did and what happened. It has no product lifecycle. A kanban card defines a deliverable and proof of completion, with acceptance criteria, scope doc, and review.

- Categories: `governance`, `merge`, `config`, `debug`, `memory`, `operational`.
- Empty `decision` for non-`operational` category returns 400 `ErrEmptyDecision`.
- Empty `actual_outcome` on close returns 400 `ErrEmptyActualOutcome`.
- Product deliverable title returns 422 `ErrProductDeliverable`.
