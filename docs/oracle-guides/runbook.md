---
title: "runbook — human-executed command sequences via ukar-cli (EP-116)"
domain: tools
tags: [runbook, ukar-cli, execute, register, audit, hybrid, pty, human-in-the-loop, ukar-system]
related_tools: [runbook.register, runbook.list, runbook.show, runbook.deactivate, runbook.runs, runbook.types, runbook.prune, runbook.delete, runbook.export, runbook.import]
search_phrases:
  - how to run a command that governance blocks for agents but allows for humans
  - how to register a command runbook in Ukar
  - how to run a runbook from the terminal with ukar-cli
  - how to restart ukar-core without the codesign and mtime trap
  - how to run an interactive step like gcloud auth without hanging
  - how to dry-run a runbook or resume with --dry-run and --from-step
  - how to pass parameters to a runbook with --param and replace {{project}}
  - how to call an Ukar tool from the terminal with ukar-cli tool passthrough
  - how to configure gcloud ADC with ukar-cli gcloud-adc-setup
  - how to restart ukar-core with launchctl kickstart and launchd KeepAlive
  - how an agent registers a runbook via MCP mcp__ukar-system__runbook_register
  - runbook.show or run returns 404 not found due to wrong workspace scoping in ukar-cli
  - how ukar-cli resolves workspace with --workspace, UKAR_WORKSPACE_ID, and cwd
  - where runbook run logs live and how to view summary and log_path in runbook.runs
  - how to read raw runbook step logs with ukar-cli runbook show-log
  - how Ukar generates a gpt-oss summary for each runbook step log
  - canonical runbook types and filtering with runbook.types and runbook.list
  - how to chain runbooks by outcome with on_success, on_failure, and always
  - how to clean up disposable one-shot runbooks with runbook.prune
  - how to use the interactive TUI ukar-cli runbook --tui
  - how to permanently delete a runbook with runbook.delete versus deactivate
  - how to export workspace runbooks as a portable bundle with runbook.export
  - how to import runbooks into another workspace for seeding or version control
  - how to share or version runbook definitions across workspaces
  - why runbook.export omits execution history and keeps only definitions
  - runbook export import bundle portability seed redact dangling-chain idempotent two-phase
  - runbook ukar-cli execute register audit hybrid pty Ukar types chain workflow prune one-shot tui delete export import
---

## runbook

The **ukar-system** MCP server exposes these tools as `mcp__ukar-system__runbook_*`: `runbook_register`, `runbook_list`, `runbook_show`, `runbook_deactivate`, `runbook_run-record`, `runbook_runs`, `runbook_types`, `runbook_prune`, `runbook_delete`, `runbook_export`, and `runbook_import`.

Runbooks are named, versioned, workspace-scoped command sequences. Agents register them as data under a card. Humans run them with `ukar-cli runbook run` under human authority. Use runbooks for commands that governance blocks for agents, such as credentials, singleton restarts, and cloud mutations. `runbook.register` performs a versioned upsert. `runbook.list` and `runbook.show` inspect runbooks. `runbook.deactivate` disables a runbook. `runbook.run-record` and `runbook.runs` save and list audit records. Each step sets `target`: `local` runs in the user shell (keeps env and ADC), and `core` runs headless via `bash-async` on `ukar-core`. Agents author runbooks through MCP, never `curl`. Execution is CLI-only (`ukar-cli`), not MCP. Each run saves stdout and stderr per step to `$HOME/.ukar/runbook-runs/<run-id>/step-N.log`. After the run finishes, Ollama `gpt-oss` generates async summaries per step and for the run. Postgres stores only summaries and absolute log paths, not raw logs.

Types and chaining (`CD-1158`): each runbook accepts an optional canonical `type`, such as `workspace-reusable`. A runbook can declare `chain` as `[{runbook_id, when}]`, where `when` is `on_success`, `on_failure`, or `always`. `runbook.types` lists canonical types and descriptions. `runbook.list` accepts optional `type` to filter results. After a run ends, `ukar-cli` follows each chain link whose `when` matches the outcome. It enforces a cycle guard using a visited set and a depth cap of 16. Dry runs never follow `chain`. A non-canonical `type` returns 400 (`ErrUnknownRunbookType`). An invalid chain (missing `runbook_id`, invalid `when`, self-reference, or unknown `runbook_id` in the workspace) returns 400 (`ErrInvalidChain`) with a closest-ID hint.

Cleanup (`CD-1159`): canonical type `one-shot` marks disposable single-use runbooks. `runbook.prune` selects runbooks of `type` (default `one-shot`) that ran at least once or stayed unused past `older_than_days` (default 7). By default it deactivates them (soft, reversible). With `hard=true`, it deletes them from Postgres. It never touches `workspace-reusable` runbooks because `type` acts as the safety gate. It returns `{pruned, count, mode}`. The 3-day retention (`CD-1156`) applies only to run records, not definitions.

TUI and delete (`CD-1160`): `ukar-cli runbook --tui` opens a full-screen Bubbletea UI. Press `r` to run via `runChain`, `e` to edit in `$EDITOR` and re-register, `d` to deactivate, or `x` to delete with `y/N` confirmation. It requires a TTY and refuses to hang without one. `runbook.delete` permanently deletes one runbook (hard, irreversible). It differs from `runbook.deactivate` (soft) and `runbook.prune` (bulk cleanup). Agents can also call it via MCP.

Portability (`CD-RUNBOOK-EXPORT-IMPORT`): `runbook.export` serializes definitions (`steps`, `type`, `chain`) into `{version, runbooks}` with no run history. Use it to seed another workspace, commit to Git, or share definitions. `runbook.import` loads that bundle into a target workspace. Both exist in MCP (`mcp__ukar-system__runbook_export` and `mcp__ukar-system__runbook_import`) and CLI (`ukar-cli runbook export` and `import`). Import is idempotent (versioned upsert) and two-phase. Phase 1 creates or updates all runbooks. Phase 2 applies `chain` links, so cross-references work regardless of order. Any chain target missing from both the bundle and the workspace appears in `dangling_chain`, and the runbook imports without that link. `redact` defaults to `true` and masks secret-like text (tokens, keys, PEM, PII) in commands and descriptions before export.

## runbook-parameters

`runbook.register` requires `id`, `title`, and `steps`. Each step uses `{command, target: local|core, description?, interactive?, confirm?, timeout_sec?, requires?, expected?, prompts?}`. `workspace_id` comes from header `X-Ukar-Workspace` or the body. Any step with `interactive:true` requires `timeout_sec>0` (no-hang invariant). The call returns the runbook with an incremented `version`. `runbook.show` and `runbook.deactivate` require `id`. `runbook.list` accepts optional `active_only` (default `true`). `runbook.run-record` accepts `id`, `runbook_id`, `status`, and `steps[]` (with absolute `log_path`). It persists immediately, and summarization runs asynchronously. `runbook.runs` accepts `runbook_id` and `limit` (default 50). It returns RunRecords with run `summary` plus step `summary` and `log_path`.

In the CLI, `ukar-cli runbook run <id>` accepts four flags. `--yes` approves `confirm` prompts. `--dry-run` prints resolved steps without running them. `--from-step N` skips earlier steps. Repeatable `--param k=v` replaces `{{k}}` in commands. `ukar-cli tool <name> --json '{...}'` passes through any Ukar tool. Audit records mask secrets as `[MASKED]`. `ukar-cli` resolves the workspace in order: `--workspace <id>`, then `UKAR_WORKSPACE_ID`, then current directory (`workspace.resolve-path`). Register and run in the same workspace.

To read raw step logs, run `ukar-cli runbook show-log <run-id> [--step N]`. It reads `$HOME/.ukar/runbook-runs/<run-id>/step-N.log` with secrets masked. It works across workspaces with no workspace resolution. Use it when `runbook.runs` shows only summaries and `file_read` blocks paths outside the project. Note that `runbook.runs` is workspace-scoped, so query the workspace where the run occurred.

`runbook.export` accepts optional `ids[]` (empty means all), `type`, `redact` (default `true`), and `workspace_id`. It returns `{version, runbooks}` with definitions only. `runbook.import` requires `bundle` (`{version?, runbooks[]}`) and accepts optional `workspace_id`. It returns `{imported, chain_applied, dangling_chain, skipped, warnings}`. `imported` counts created or updated runbooks. `chain_applied` counts links applied in phase 2. `dangling_chain` lists unresolved chain targets. Re-importing the same bundle is safe and creates no duplicates.

## runbook-example

```text
# Agent registers a runbook (data only, under a card)
runbook.register id="db-migrate" title="Run migrations" steps=[{"command":"make migrate","target":"local","confirm":true,"timeout_sec":300}]

# Human runs it in the terminal (authorized, audited)
ukar-cli runbook list
ukar-cli runbook show db-migrate
ukar-cli runbook run db-migrate --yes
ukar-cli runbook run db-migrate --dry-run          # print without running
ukar-cli runbook run db-migrate --from-step 2      # resume at step 2

# Runbook with parameters for ADC setup (human runs gcloud auth)
ukar-cli runbook run gcloud-adc-setup --param project=acme-api-qa

# Generic tool passthrough and audit trail (run/step summary + log_path)
ukar-cli tool runbook.list --json '{"active_only":true}'
runbook.runs runbook_id="db-migrate" limit=10
# Returns: {runs:[{status, summary, steps:[{index, status, summary, log_path}]}]}
# gpt-oss writes summary asynchronously; full log stays at log_path (not Postgres)

# Export and import (CD-RUNBOOK-EXPORT-IMPORT)
runbook.export                                  # all workspace runbooks
runbook.export type="workspace-reusable"        # one type only
runbook.export ids=["db-migrate","gcloud-adc-setup"] redact=true
# Returns: {version:"1", runbooks:[{id, title, steps, type, chain}, ...]} (no run history)
runbook.import bundle={"version":"1","runbooks":[...]} workspace_id="OTHER_WS"
# Returns: {imported:2, chain_applied:1, dangling_chain:[], skipped:0, warnings:[]}
ukar-cli runbook export > bundle.json            # equivalent CLI command
ukar-cli runbook import --file bundle.json
```

## runbook-errors

`runbook.show` and `runbook.deactivate` with a missing `id` return 404 (`ErrRunbookNotFound`). `runbook.register` with a missing `command` or invalid `target` returns 400 (`ErrInvalidStep`). An `interactive:true` step without `timeout_sec>0` returns 400 by the no-hang invariant. Running `ukar-cli runbook run` against an outdated core without these tools returns HTTP 405 or 404. A step that exceeds `timeout_sec` records `failed` with a timeout detail and never hangs. In non-interactive mode without `--yes`, a `confirm:true` step becomes `skipped`. A frequent 404 on `runbook.show` or `run` comes from a workspace mismatch. Align the workspace via `--workspace <id>`, `UKAR_WORKSPACE_ID`, or the workspace directory. Outside any workspace, `ukar-cli` fails explicitly with no silent default.

## runbook-antipatterns

Do not place agent-allowed commands into a runbook just for automation. Reserve runbooks for commands that require human authority. Do not set `target: core` for steps that need the user environment (`gcloud auth`, ADC). Core runs headless, so use `target: local`. Never define an interactive step without `timeout_sec` and `prompts` (`match`/`respond` or `ask_user`). Missing timeouts cause hangs. In redeploy runbooks, never run `codesign` before rebuild (mtime trap). Use the order: rebuild, `codesign`, restart. Restart with `launchctl kickstart -k gui/$(id -u)/dev.ukar.core` because `ukar-core` runs under `launchd` `KeepAlive`. Never start `./dev/run.sh` in the background. It fights `launchd` and triggers respawn and rebuild storms. Never save plaintext secrets in steps or audits. Use env references and `[MASKED]`. Do not author runbooks via `curl`. Use `mcp__ukar-system__runbook_register`. Do not register in one workspace and run in another.

Do not set `redact=false` when exporting bundles to Git or another workspace. Keep the default `redact=true` to avoid leaking tokens, PEM keys, or PII. Use `redact=false` only for trusted local round-trips. Do not expect `runbook.export` to include run history. It exports definitions only (`steps`, `type`, `chain`). Do not ignore `dangling_chain` in import results. It flags chain links missing from both the bundle and target workspace. Include the target in the bundle or register it first.
