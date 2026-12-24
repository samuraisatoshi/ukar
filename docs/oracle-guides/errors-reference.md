title: errors reference guide
namespace: oracle
tags: [errors, http-codes, 400, 404, 409, 422, 500, 503, kanban, cardtask, sprint, grooming, kb, workspace, deploy, domainmap, rag, diagnostics]
domain: errors
search_phrases:
  - errors reference kanban cardtask sprint grooming kb workspace deploy domainmap rag
  - errors http 400 404 409 422 500 503 kanban card sprint ErrNotGroomed ErrNoSprint
  - errors internal unmapped 500 kanban cardtask validate sprint not active review gate stale


## errors-kanban-card

The central map `kanbanErr` (`internal/infra/httpapi/kanban/kanban.go`) translates kanban card errors to HTTP status codes:
- `ErrNotFound` -> 404.
- `ErrEmptyEvidence` -> 400.
- `ErrCollision` -> 409.
- `workspace.ErrUnauthorized` -> 403.
- Domain validation errors -> 422.
- Unmapped errors -> 500 `"internal error"`.

The most common gate error is 422 `"kanban: card is not groomed (needs scope doc and >= 2 criteria)"` (`ErrNotGroomed`).
`IsGroomed` requires `ScopeDoc != ""` and `len(Criteria) >= 2`.
Before moving to `doing`, call `kanban_card-criteria-add` at least twice and set the scope doc with `kanban_card-scope-doc`.

Moving to `doing` checks these gates in order and returns 422 on failure:
- `ErrNotGroomed`: card needs a scope doc and at least 2 criteria.
- `ErrNoSprint`: `"kanban: card must be assigned to a sprint before doing"`. Call `kanban_card-assign-sprint`.
- `ErrNoAgent`: `"kanban: card must have an assigned agent before doing"`. Call `kanban_card-assign agent=...`.
- `ErrNoCardTasks`: `"kanban: card must have at least 1 task before doing — run cardtask_decompose to decompose"`. Run `cardtask_decompose`.
- `ErrDependencyOpen`: `"kanban: card has unresolved dependencies"`. Close dependencies or clear them with `kanban_card-unblock`.

Other 422 card errors:
- `ErrInvalidTransition`: `"kanban: invalid status transition"`. The FSM rejects the target state.
- `ErrWipExceeded`: `"kanban: WIP limit exceeded for column"`.
- `ErrGateNotMet`: `"kanban: required gate not met for phase"`. Call `kanban_gate-pass` or `kanban_gate-skip` with `evidence`.
- `ErrCriteriaNotMet`: `"kanban: all acceptance criteria must be met before done"`. Call `kanban_card-criteria-meet`.
- `ErrNoACsMet`: `"kanban: at least one acceptance criterion must be met before review"`.
- `ErrInvalidPriority`, `ErrEmptyCardID`, `ErrEmptyTitle`.
- `ErrReviewGateStale`: `"kanban: review gate: stale artifacts — run domainmap + RAG index + update vault doc before review"` (CD-1004: 422).
- `ErrScopeDocStale`: `"kanban: scope doc not marked as implemented — update ## Status before closing"` (CD-1004: 422).

The real FSM is `backlog -> grooming -> ready -> doing -> review -> tested -> done`.
`blocked` is reachable from `doing` or `review`, and `discarded` is a terminal state.
Skipping states triggers `ErrInvalidTransition`.
`ErrEmptyEvidence` (`"kanban: evidence must not be empty for gate pass/skip/fail"`) returns 400.
A 500 `"internal error"` on a card move usually indicates an unmapped sentinel. See `errors-internal-unmapped` (`ErrSprintNotActive`, `ErrInvalidVelocity`, `ErrSelfDependency`).

## errors-kanban-cardtask

CardTasks use the FSM `draft -> ready -> doing -> validated -> integrated`.
Reverse transitions exist for `ready -> draft`, `doing -> ready`, and `validated -> doing`.
`integrated` is terminal.

The `cardTaskErr` map translates errors:
- `ErrNotFound` -> 404.
- Domain validation sentinels -> 422.
- `ErrNotAllValidated` -> 409.
- Ad-hoc service error strings -> 500 `"internal error"`.

Domain 422 errors:
- `ErrInvalidTransition`: `"cardtask: transition not allowed by FSM"`.
- `ErrEmptyTaskID`.
- `ErrEmptyCardID`: `"cardtask: card_id must not be empty"`.
- `ErrEmptyCardSummary`: `"cardtask: card_summary must not be empty"`.
- `ErrEmptyUnit`: `"cardtask: unit name and type must not be empty"`.
- `ErrInvalidUnitType`: `"cardtask: unit type must be aggregate, class, or interface"`.
- Invalid `cardtask_move`: 422 `"invalid FSM transition: <from> → <to>"`.

`cardtask_dispatch` requires the task in `ready`:
- Outside `ready`, it returns 422 `"dispatch: task <id> is <status> — must be ready"` (wraps `ErrInvalidTransition`). Move `draft -> ready` first with `cardtask_move`.
- Missing workspace returns 404 `"workspace \"<id>\" not found — cannot resolve repoRoot"`.
- Workspace without directory returns 400 `"workspace \"<id>\" has no directory registered"`.

`cardtask_validate` runs per task (`id`, `approved`) and requires the task in `doing`:
- Outside `doing`, it returns `"validate: task <id> is <status> — must be doing"`. The handler does not map that string, so HTTP returns 500 `"internal error"`. Expect this behavior; it is not an infrastructure bug.
- `approved=true` moves `doing -> validated`.

`cardtask_integrate(card_id)` moves all tasks from `validated` to `integrated` together.
If any task is not `validated`, it returns 409 `ErrNotAllValidated` (`"cardtask: not all tasks validated"`).

`cardtask_decompose` errors:
- Missing `card_id` returns 400 `"card_id is required"`.
- Invalid `unit.type` returns 422 `"unit.type must be aggregate, class, or interface — got: <type>"`.
- No units and no AC on the card returns 500 `"cardtask.decompose: no units — supply Units or add AC to Card <id>"`.

Correct flow: decompose, list, move to `ready`, dispatch, execute, validate with `approved=true` (all tasks), then integrate.

## errors-kanban-sprint

Sprints enforce separate gates:
- `kanban_sprint-create` without `goal` returns 400 `"goal is required: sprint must have a value delivery goal"`.
- Activation without `goal` triggers `ErrSprintGoalRequired` (`"kanban: sprint must have a value delivery goal before activation"`) -> 422.
- Missing `id` or `name` returns 400 `"id and name are required"`.
- Missing `workspace_id` returns 400 with the legacy literal `` `workspace_id obrigatorio` `` (meaning `workspace_id` required).

The central scope error is `ErrSprintFrozen` (`"kanban: sprint scope is frozen — use kanban.sprint-swap to exchange cards in an active sprint"`) -> 422.
Active sprints lock their scope.
Do not call `kanban_card-assign-sprint` to change an active sprint.
Use `kanban_sprint-swap` with `sprint_id`, `remove_card_id`, and `add_card_id`.
Missing swap parameters return 400 `"sprint_id, remove_card_id and add_card_id are required"`.
You cannot swap out a card in `doing` or `review`.

`kanban_sprint-activate` blocks activation if another active sprint has cards in `doing`.
This prevents two active sprints with concurrent WIP.

Watch for `ErrSprintNotActive` (`"kanban: card sprint must be active before doing — use /scrum-master plan to activate sprint"`).
`kanbanErr` omits this sentinel, so it returns 500 `"internal error"`. See `errors-internal-unmapped`.

Hotfix pattern: create a minimal dedicated sprint and assign the card before activation. Activation locks the sprint scope.

## errors-kanban-grooming

`kanban_grooming-validate` depends on Ollama and configured readers:
- 503 `"ollama unavailable: <details>"` when Ollama is offline. This also affects `auto-groom`, `fast-track`, `sdd-tla classify`, and `conflict-detect` (all return 503 instead of panic).
- 503 `"grooming-validate: card reader and gate repo not configured"` when ports lack wiring.
- 404 when the card does not exist.
- 200 with `blocked=true` when the card has 0 cardtasks. Decompose the card first.

The response contains about 12 fields: `groomed`, `sdd_tla_eval`, `complexity_profile`, `ac_completeness`, `suggested_tasks`, `gate_created`, `blocked`, `signals`, `advisory`, `confidence`, and `verify_issues`.

Operational notes:
- The grooming LLM can be unreliable. Retry transient failures.
- `auto-groom` can also block with `"auto-groom blocked: sdd-tla gate pending for card <id>"` when the `sdd-tla` gate waits for review. Pass or handle that gate first.
- A 503 error almost always means Ollama is offline or a model is absent, not a governance error.

## errors-workspace-kb

Workspace context errors:
- `workspace_set-context` and `workspace_get-context` require `id`. Missing `id` returns 400 `"id is required"`.
- `workspace_register` requires `id`, `name`, and `directory`. Any missing field returns 400.

Knowledge Base errors (`kb.go`):
- `kb-add` requires `workspace_id`, `problem`, and `solution`. Missing fields return 400 `"workspace_id, problem, and solution are required"`.
- Size limits return 422 via `err.Error()`: `"kb: problem exceeds 2000 characters"` and `"kb: solution exceeds 3000 characters"`.
- The KB lifecycle is `draft -> published`.
- `publish` works only from `draft`. Other states return 422 `"kb: invalid status transition"`.
- Updating a published entry returns 422 `"kb: cannot update a published entry"`.
- The ID parameter is `kb_id`, not `entry_id`. Missing `kb_id` returns 400 `"kb_id is required"`.
- Unknown or deleted `kb_id` returns 404 `"kb: entry not found"`.
- `kb-search` returns only `published` entries. Drafts do not appear in search results.
- `kb-session-load` requires `workspace_id` and returns 400 when absent.
- Unconfigured `kb_activate` returns 503 `"kb_activate not configured"`.
- `kb-activate` requires `kb_entry_ids` and `outcome`, or returns 400 `"kb_entry_ids and outcome are required"`.
- Internal repository errors in `kb-search` and `session-load` return 500 with `err.Error()`.

## errors-deploy

Deploy handlers check parameters early:
- `deploy_pipeline-init` without `id` or `service` returns 400 `"id and service are required"`.
- `deploy_manifest-save` with an invalid `workload_type` returns 422 `"unknown workload_type ... valid values: cloud-run, go-binary, static-site"`.
- `deploy_generate-pipeline` without `service` returns 400 `"service is required"`.
- `deploy_preflight` without `workspace_id` returns 400. It returns `{ok, checks:[{name, status, detail}]}`. `ok=false` signals a failed check, not always an HTTP error. Inspect each `check.status` and `check.detail`.

General deploy handler pattern:
- Missing required fields return 400 with the field names.
- Invalid types or enums return 422.
- Artifact write or infrastructure failures return 500 with details.

Project context: Azure has no active CI/CD pipeline. Validation runs locally (build, vet, test, e2e). A green manifest deploy does not mean a remote PR gate exists.

## errors-domainmap

Domainmap handlers (`internal/infra/httpapi/rag/domainmap*.go`) validate `workspace_id` and `root`:
- Missing `workspace_id` returns 400 `"workspace_id is required"`.
- Unregistered workspace with no `root` returns 400 `"workspace not found and root not provided"` or `"root is required (or register workspace with a directory)"`.
- A `root` outside the allowed base returns 400 `"invalid or out-of-base analyze root"`.

Specific handler requirements:
- `where-is`, `impact`, and `implementors` require `workspace_id` and `fqn` (400 `"workspace_id and fqn are required"`).
- `query` requires `workspace_id` and `query` (400 `"workspace_id and query are required"`).
- `entity-list` requires `workspace_id` and `name` (400 `"workspace_id and name are required"`).

`statusForDomainmapErr` translates domain errors:
- `ErrNotFound` -> 404 `"domainmap: not found"`.
- `ErrDuplicateFQN` -> 409 `"domainmap: duplicate FQN"`.
- `ErrFederateNotSupported` -> 501 `"domainmap: federate not supported for this workspace or language"`.
- All other errors -> 500.

Other domain sentinels:
- `ErrTypeCheckRequired`: `"domainmap: type-check extraction required for this operation"`. The operation needs type-check mode, but the snapshot uses syntax-only mode.
- `ErrSnapshotTooLarge`: `"domainmap: snapshot exceeds workspace size limit"`.
- `ErrEmptyFQN`, `ErrInvalidRelationKind`.

Async jobs (`domainmap_analyze-async` and `rag-index`):
- Success returns 202 Accepted with `job_id`.
- Status check without `job_id` or `workspace_id` returns 400 `"job_id or workspace_id is required"`.
- Unknown job returns 404 `"job not found"`.
- Ignore-file write failure returns 500 `"write ignore file: <details>"`.

## errors-rag

`rag_oracle-search` and domainmap RAG sanitize queries before searching:
- `rag_oracle-search` without `query` returns 400 `"query is required"`.
- `rag_oracle-index` with an empty list returns 400 `"documents must not be empty"`.

Generic RAG (`rag.go`):
- Empty document index returns 400 `"documents must not be empty"`.
- Empty query returns 400 `"query must not be empty"`.
- Each chunk requires `id` and `text`, or returns 400 `"each chunk requires id and text"`.

`domainmap_rag-search` routes sanitization errors by code:
- `ErrEmptyQuery` (`"domainmap: query must not be empty"`) -> 400.
- `ErrQueryInjection` (`"QUERY_INJECTION_PATTERN"`, triggers on patterns such as `"ignore previous"` or `"system:"`) -> 422.
- Internal search errors -> 500.

Full reindex (`domainmap_rag-index` with `full`) enforces a 1-hour cooldown per workspace.
Inside that window, it returns 429 Too Many Requests `ErrReindexRateLimited` (`"REINDEX_RATE_LIMITED"`).
Wait for the cooldown or run an incremental index.

The `rag` domain also defines `ErrEmptyText` (`"rag: empty document text"`).
The embedding model is `embeddinggemma` via Ollama (768 dimensions).
Embedding failures return 500 or 503 depending on the layer.

## errors-internal-unmapped

Several valid sentinels do not appear in the `kanbanErr` switch.
They return HTTP 500 `"internal error"` even though their messages describe the cause.
Recognize them by the message string so you do not treat them as infrastructure bugs.

CD-1004 moved `ErrReviewGateStale` and `ErrScopeDocStale` to 422. The handler now maps both errors.

Unmapped sentinels that return 500:
- `ErrSprintNotActive`: `"kanban: card sprint must be active before doing — use /scrum-master plan to activate sprint"`. Activate the sprint first.
- `ErrInvalidVelocity`: `"kanban: velocity must not be negative"`.
- `ErrSelfDependency`: `"kanban: a cannot depend on itself"`.
- Construction sentinels: `ErrEmptyName`, `ErrEmptySprintID`, `ErrEmptyEpicID`, `ErrEmptyGate`.

Rule of thumb: read the literal message on any 500 `"internal error"`.
Messages starting with `"kanban:"`, `"cardtask:"`, `"validate:"`, or `"cardtask.decompose:"` indicate an unmapped governance precondition.
Fix the precondition.
A 500 without a domain message indicates a real infrastructure or repository failure.
