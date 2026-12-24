title: "security surface PR gate — refuse a PR whose head commit has a new critical or high fail"
namespace: oracle
domain: tools
tags: [security, secsurf, gate, pull-request, baseline, waiver, firebase, azure-pr]
related_tools: [azure-pr-create, azure-pr-merge, security.surface-check, ref.read]
search_phrases:
  - "azure-pr-create answered 422 security surface gate refused the pull request"
  - "how do I turn on the security gate for a repository"
  - "generate the security surface baseline of a repository"
  - "add a waiver for a security surface check"

## security-surface-gate

The security surface gate runs inside `azure-pr-create` and `azure-pr-merge`. It has no standalone tool.

File `config/secsurf-gate.yaml` in `ukar-core` lists each gated repository. Each entry sets workspace, ADO project, repository forms (name and ID), and protected target branches.

If the file omits a repository or target branch, no gate runs. Create and merge work without extra calls.

`azure-pr-create` checks the head commit of the source branch. `azure-pr-merge` reads the PR again and checks its current source commit. The merge completes only that commit, so a newer push makes ADO reject it.

The gate runs `security.surface-check` on the source commit. Only `critical` or `high` failures block the PR. A `needs_evidence` verdict does not block.

The gate reads the required baseline (`.ukar/security-surface/baseline.yaml`) and optional waivers (`.ukar/security-surface/waivers.yaml`) from the target commit. A PR cannot excuse itself.

Baselines and waivers cannot hide a detector error. Fix the cause in the repository. For example, a broken `firebase.json` blocks every PR until you fix it.

## security-surface-gate-parameters

- `config/secsurf-gate.yaml`: holds `version: 1` and `repos`, a list of `{workspace, project, repositories, branches}`. Use short branch names such as `dev`. Unknown keys return an error.
- Missing config file means no gate runs. The `ukar-core` log prints a `WARN` with the path. An invalid config file rejects every PR with the cause.
- `ukar-core` reads the file at start. Restart `ukar-core` after every change.
- `baseline.yaml`: holds `version: 1` and `entries`, a list of `{check, path}`. The `path` is the subject of the failed outcome. Generate this file; never edit it by hand.
- `waivers.yaml`: holds `version: 1` and `waivers`, a list of `{check, path, reason, expires, approver}`. `expires` uses `YYYY-MM-DD`. The waiver stays valid until the end of that day in UTC.

## security-surface-gate-example

Generate the baseline on the future target commit, then commit the file. The command uses read-only transactions on the live DB and runs no migration.

```text
config/secsurf-gate.yaml: version: 1, repos: [{workspace: MY_WS, project: MyProject, repositories: [my-repo, <repo guid>], branches: [dev, main]}]
ukar-core secsurf-baseline --workspace MY_WS --rev <full commit id> --out .ukar/security-surface/baseline.yaml --report /tmp/report.json
azure-pr-create {...,"target_branch":"dev"} -> 422 "security surface gate: commit <c> has 1 blocking fails\n- critical rtdb-root-not-open at database.rules.json: new fail: ... Fix: Set the root .read and .write to false ...\nReport: ref:secsurf-report:MY_WS@<c>#..."
```

Regenerate the baseline right before you add a repository to `config/secsurf-gate.yaml`. Then restart `ukar-core`.

## security-surface-gate-errors

- Status 422 with `"refused the pull request"`: each line lists one blocking fail with check ID, subject, reason, and fix hint. Fix the code, or add a waiver on the target branch.
- Status 422 with `"has no .ukar/security-surface/baseline.yaml"`: generate the baseline and merge it into the target branch first.
- Status 422 with `"git fetch"`: the source or target commit is missing from the local workspace repository. Run `git fetch` there and retry.
- Status 422 with `"the gate config did not load"`: `config/secsurf-gate.yaml` is invalid. Fix the error named in the message and restart `ukar-core`.
- Status 422 with `"detector error"`: the check cannot evaluate a file. Fix the file. Baselines and waivers do not resolve this error.

## security-surface-gate-antipatterns

- Do not put a waiver inside the PR that needs it. The gate reads waivers from the target branch only.
- Do not edit `baseline.yaml` by hand to ignore a new failure. Fix the failure, or add a waiver with an approver and expiry date.
- Do not mask a subject in the baseline. The gate matches the check ID and exact subject.
- Do not put the gate config inside `config/security-surface`. The pack loader reads every YAML file there as a pack.
- Do not read `needs_evidence` as safe. The gate does not block it, but `security.surface-check` does not mark the report clean.
