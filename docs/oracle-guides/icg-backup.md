title: ICG backup and snapshot - Git-versioned export, restore, and workspace mapping
domain: tools
tags: [icg, backup, snapshot, disaster-recovery, git, restore]
related_tools: [icg.env-workspace-link, icg.snapshot-export, icg.snapshot-restore, icg.entity-history, icg.import-from-state]
search_phrases:
  - ICG backup and restore for postgres corruption
  - how to version infrastructure snapshots in git
  - icg.snapshot-export icg.snapshot-restore icg.env-workspace-link
  - disaster recovery for infra config graph
  - difference between icg.entity-history and icg.snapshot-export

## icg.env-workspace-link

`icg.env-workspace-link` maps an ICG environment to the workspace Git repository that stores its backup snapshots.
Run it before `icg.snapshot-export` or `icg.snapshot-restore`.
Without this mapping, both tools fail with an explicit error instead of skipping the commit silently.

None of the eight ICG tables store `workspace_id`; they store only a free-string `Env`.
The mapping lives in a separate table named `icg_env_workspace`.

Migration `0121` (`CD-ICG-ENV-WORKSPACE-FK`) adds a `NOT VALID` foreign key from `env` to `icg_env_workspace.env`.
It covers `icg_entities`, `icg_gates`, `icg_session_markers`, `icg_compliance_runs`, and `icg_assessments`.
This foreign key is not active in production yet; it waits for an `ukar-core` restart and real environment mappings.
Once active, writes for unmapped environments fail immediately. Existing rows stay unaffected.

## icg.env-workspace-link-parameters

- `env` (string, mandatory): ICG environment name, such as `"prod"`.
- `workspace_id` (string, mandatory): ID of a workspace already registered in Ukar. `WorkspaceRootResolver` resolves the physical repository path during export or restore, not during link.
- Returns `{ack: true, env, workspace_id}`.

## icg.env-workspace-link-example

`icg.env-workspace-link env="prod" workspace_id="UKAR"` returns `{ack: true, env: "prod", workspace_id: "UKAR"}`.
Calling it again with the same `env` overwrites the mapping (upsert by `env`).

## icg.env-workspace-link-errors

- Empty `env` or `workspace_id` returns `400` `"env and workspace_id are required"`.
- The link call does not verify that `workspace_id` exists. `WorkspaceRootResolver` checks it later during export or restore, so an invalid ID fails then.

## icg.env-workspace-link-antipatterns

- Do not skip `icg.env-workspace-link` before export or restore. Both tools fail explicitly with `"no workspace mapped for env"`.
- Do not assume a successful link proves `workspace_id` is valid. Validation runs only on the first real export or restore.

## icg.snapshot-export

`icg.snapshot-export` exports the full ICG state for an environment to `.icg-snapshots/<env>.json` in the mapped workspace repository.
It exports declared entities and edges plus global catalogs (entity types, relation types, policies, templates) in the same file.
It commits and pushes to a dedicated `icg-snapshots/<env>` branch, never to the development branch.

The read runs inside a Postgres `REPEATABLE READ` read-only transaction to capture a consistent snapshot under concurrent writes.
Each commit runs in an isolated Git worktree that the tool creates and deletes per call. It never touches the main checkout.

Besides manual calls, every real ICG mutation (`icg.entity-register`, `icg.edge-link`, `icg.policy-add`) triggers a background export for affected environments.
One worker coalesces those exports instead of calling Git once per mutation.

## icg.snapshot-export-parameters

- `env` (string, mandatory).
- Returns `{path, branch, commit_sha}`.
- `path` is relative to the repository root. The file exists only on the dedicated branch, never in the main checkout.
- `commit_sha` stays valid even if `git push` fails. The tool keeps the local commit and retries on the next export.

## icg.snapshot-export-example

`icg.snapshot-export env="prod"` returns `{path: ".icg-snapshots/prod.json", branch: "icg-snapshots/prod", commit_sha: "a1b2c3d"}`.
To inspect the file, run: `git -C <repo> show icg-snapshots/prod:.icg-snapshots/prod.json`.

## icg.snapshot-export-errors

- Empty `env` returns `400` `"env is required"`.
- An unmapped `env` returns `"no workspace mapped for env — call icg.env-workspace-link first"`.
- A `git push` failure (network or non-fast-forward) returns an error with the local `commit_sha`. The next export retries the push automatically.

## icg.snapshot-export-antipatterns

- Do not confuse `icg.snapshot-export` with `icg.entity-history` or `icg.edge-history`. History tools provide a read-only append-only audit trail and cannot restore state. `icg.snapshot-export` provides real backup and disaster recovery.
- Do not look for the snapshot file in the main checkout (`git status` or `ls`). It lives only on the dedicated branch to keep the dev branch clean.
- Do not treat snapshot data as protected secrets. Git stores snapshots in plain text with the same exposure as committed Terraform files. Version `v1` has no encryption or secondary storage.

## icg.snapshot-restore

`icg.snapshot-restore` reads the latest snapshot for an environment from its dedicated branch with `git show` (no checkout needed).
It writes everything back to Postgres in this fixed order: entity types, relation types, policies, templates, entities, edges, assessments, gates.
It never reorders those steps and stops on the first error instead of applying partial state.

It reuses the same idempotent reconciliation as `icg.import-from-state` and `icg.discover` for entities.
Every write is idempotent, so running restore twice is safe.

## icg.snapshot-restore-parameters

- `env` (string, mandatory).
- `dry_run` (bool, optional, default `false`). When `true`, it returns only the entity diff (`new`, `updated`, `unchanged`) without writing data.
- Returns `{env, dry_run, entities: {new, updated, unchanged, persisted}, edges_total, types_total, relation_types_total, policies_total, templates_total}`.

## icg.snapshot-restore-example

`icg.snapshot-restore env="prod" dry_run=true` returns the diff without applying changes.
`icg.snapshot-restore env="prod"` applies changes and returns `entities.persisted=true`.

## icg.snapshot-restore-errors

- Empty `env` returns an error.
- An unmapped `env` returns the same explicit error as `icg.snapshot-export`.
- An `env` with no snapshot branch returns an explicit error asking whether `icg.snapshot-export` already ran for that `env`.
- A failure at any step stops restore immediately and never applies partial state.

## icg.snapshot-restore-antipatterns

- Do not run `icg.snapshot-restore` on an environment with newer data before you review `dry_run`. Restore performs idempotent upserts without smart conflict merging. It keeps rows created after the last export, so state can differ from the snapshot.
- Do not expect partial restore granularity, such as one entity or one environment slice. Restore is all-or-nothing within the snapshot file.
