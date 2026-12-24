---
title: "azure-pr - Manage Azure DevOps pull requests with Ukar"
domain: tools
tags: [azure, pr, pull-request, devops, approve, merge, ado, ukar-infra]
related_tools: [azure-pr-create, azure-pr-get, azure-pr-list, azure-pr-update, azure-pr-approve, azure-pr-merge, azure-pr-abandon]
search_phrases:
  - create a pull request in Azure DevOps with Ukar
  - approve or merge a PR in Azure DevOps
  - list open PRs in an ADO repository
  - abandon or close a PR in Azure DevOps
  - update title description or reviewers of an ADO PR
  - which tool manages Azure DevOps PRs in Ukar
---

## azure-pr

These tools manage the pull request (PR) lifecycle in Azure DevOps (ADO).

- `azure-pr-create repoId="<repo>" sourceBranch="<src>" targetBranch="<tgt>" title="<t>"` creates a PR and returns `{pr_id, url, status}`.
- `azure-pr-get pr_id=<id>` returns PR details (status, reviewers, merge status, and conflicts).
- `azure-pr-list repoId="<repo>"` lists repository PRs with status and branch filters.
- `azure-pr-update pr_id=<id>` updates the title, description, or reviewers.
- `azure-pr-approve pr_id=<id>` approves the PR with the current identity (`vote = approved`).
- `azure-pr-merge pr_id=<id>` merges the PR. The PR needs approval and zero conflicts.
- `azure-pr-abandon pr_id=<id>` closes the PR without a merge.

## azure-pr-parameters

- `azure-pr-create`: `repoId` (repository name or GUID), `sourceBranch`, `targetBranch`, and `title` are required. Optional parameters are `description`, `reviewers` (email list), and `isDraft` (boolean).
- `azure-pr-get`, `azure-pr-approve`, `azure-pr-merge`, `azure-pr-abandon`: `pr_id` (integer) is required.
- `azure-pr-list`: `repoId` is required. Optional `status` accepts `active|completed|abandoned` (default `active`). Optional `sourceBranch` and `targetBranch` filter branches.
- `azure-pr-update`: `pr_id` is required. Optional parameters are `title`, `description`, and `reviewers`. The tool updates only the fields that you pass.
- `azure-pr-merge`: `pr_id` is required. Optional `mergeStrategy` accepts `squash|rebase|rebaseMerge|noFastForward` (default `squash`). Optional `deleteSourceBranch` is a boolean.

## azure-pr-example

```text
# Create PR from dev to staging
azure-pr-create repoId="ukar" sourceBranch="dev" targetBranch="staging" title="feat(CD-1086): oracle guides ukar-infra azure" description="Covers azure-pr/pipeline/board oracle guides" reviewers=["alice@example.com"]

# Read PR details
azure-pr-get pr_id=42
# Returns: {pr_id:42, status:"active", mergeStatus:"succeeded", reviewers:[{name:"Alice",vote:"approved"}]}

# List active PRs
azure-pr-list repoId="ukar" status="active"

# Approve and merge
azure-pr-approve pr_id=42
azure-pr-merge pr_id=42 mergeStrategy="squash" deleteSourceBranch=false

# Abandon PR
azure-pr-abandon pr_id=43
```

## azure-pr-errors

- `azure-pr-create` with a missing `sourceBranch` returns 404.
- `azure-pr-create` with an existing PR for the same branch pair returns 422 `"PR already exists"`.
- `azure-pr-merge` with conflicts returns 422 `"merge conflict detected, resolve before merging"`.
- `azure-pr-merge` without approval returns 422 `"minimum approval count not met"`.
- `azure-pr-approve` on a PR that the same user already approved returns 422.
- `azure-pr-abandon` on a completed PR returns 422 `"cannot abandon completed PR"`.
- `azure-pr-get` with a missing `pr_id` returns 404.

## azure-pr-antipatterns

- Do not run `azure-pr-merge` before you check `azure-pr-get`. Confirm zero conflicts and `mergeStatus` equal to `succeeded`.
- Do not create PRs directly into `main`. Follow the Ukar branch flow (`dev` to `staging` to `main`) to avoid reverts.
- Do not abandon a PR with `azure-pr-abandon` to restart work. Update it with `azure-pr-update`. Abandoning loses history.
- Do not put secrets or credentials in the PR `description`. ADO history keeps that field visible.
