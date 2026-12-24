title: "security.surface-check — deterministic security surface report of one commit"
namespace: oracle
domain: tools
tags: [security, secsurf, surface-check, gate, report, packs, verdict, commit]
related_tools: [security.surface-check, ref.read, icg.policy-list, workspace.info]
search_phrases:
  - "how do I run the security surface check of a commit"
  - "security_surface-check summary failing needs_evidence ref"
  - "is this commit clean for the security gate"
  - "read the full secsurf report of a commit"

## security-surface-check

`security_surface-check` runs the security surface check for one commit in one workspace. The result is deterministic.

The tool calls `POST /tools/security.surface-check` on `ukar-core`. The core reads the committed git tree of the workspace, never the working folder.

The core resolves the commit stack, activates the packs in `config/security-surface`, and runs every check in each active pack.

A model never gives a verdict. Each check returns `pass`, `fail`, or `needs_evidence`. An attestation check returns `needs_evidence`, never `pass`.

A detector error returns `fail` with the error text. An `icg_policy` check reuses the ICG evaluator without writing data.

The core stores the full report in table `secsurf_reports`. The response contains a summary and a `ref:secsurf-report:` reference. Read the full report with `ref_read`.

The report is clean only when it has zero `fail`, zero `needs_evidence`, zero findings, and zero skipped files.

## security-surface-check-parameters

- `workspace_id`: required string. The workspace needs a `git_root` or a git checkout directory.
- `sha`: required string. Provide a commit ID or revision. The core resolves it to the full commit ID. It refuses revisions that start with `"-"`.

The JSON response contains `key`, `ref`, `workspace`, `commit`, `summary`, `failing`, `needs_evidence`, and `findings`.

- `summary` holds counts for `pass`, `fail`, `needs_evidence`, `critical_fail`, `findings`, `skipped_files`, and boolean `clean`.
- `failing` lists each failed check as `"<severity> <check id>"`.
- A Snyk check reads `<scan dir>/<workspace>/<commit>.json`. The scan dir is `UKAR_SECSURF_SCAN_DIR`, or `$HOME/.ukar/secsurf/scans` by default.

## security-surface-check-example

The lines below show one call, its response, and how to read the full report.

```text
{"workspace_id":"MY_WS","sha":"HEAD"} -> {"key":"MY_WS@<commit>#<rules>#<tbox>#<inputs>#<evidence>","ref":"ref:secsurf-report:MY_WS@<commit>#...","commit":"<commit>","summary":{"pass":9,"fail":1,"needs_evidence":2,"critical_fail":1,"clean":false},"failing":["critical firebase-rules-no-open-write"],"needs_evidence":["high snyk-code","medium owner-review"]}
ref_read {"ref":"ref:secsurf-report:MY_WS@<commit>#..."} -> the indented report JSON, with each check, its outcomes and its evidence
```

Two calls on the same commit with the same packs and stored state return the same key and report.

## security-surface-check-errors

- Status 400 indicates a bad request: `workspace_id` or `sha` is empty, or the body is invalid JSON.
- Status 422 means the check cannot run. The text names the cause: unknown workspace, missing git root, missing local revision, or store error. Fix the cause and retry.
- Status 503 means the core failed to load packs or ontology at start. Check the `ukar-core` log, fix the pack, and restart `ukar-core`.
- A detector error is not an HTTP error. It returns a failed check with the error text in its evidence.
- Calling `ref_read` with a report reference from another workspace returns an unknown ref error.

## security-surface-check-antipatterns

- Do not read a `needs_evidence` verdict as a pass. The report is clean only when `summary.clean` is `true`. The PR gate blocks only `critical` or `high` failures.
- Do not run the check on a dirty working folder expecting uncommitted changes. Commit first. The core reads the commit only.
- Do not ask a model to waive a critical check. Only an owner can grant a waiver outside this tool.
- Do not copy the full report into a card or note. Put the `ref` there instead.
- Do not edit the Snyk result file by hand to alter a verdict. The file must match the commit, and a bad file returns `fail`.
