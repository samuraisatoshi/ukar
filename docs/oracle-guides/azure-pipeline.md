---
title: "azure-pipeline - Manage Azure DevOps CI/CD pipelines with Ukar"
domain: tools
tags: [azure, pipeline, cicd, trigger, cancel, retry, devops, ado, ukar-infra]
related_tools: [azure-pipeline-trigger, azure-pipeline-get, azure-pipeline-list, azure-pipeline-status, azure-pipeline-history, azure-pipeline-cancel, azure-pipeline-retry]
search_phrases:
  - trigger an Azure DevOps pipeline with Ukar
  - check Azure DevOps pipeline status or history
  - cancel or retry an Azure DevOps pipeline
  - list pipelines in an ADO project with Ukar
  - which tool interacts with Azure CI/CD pipelines
  - monitor pipeline runs in Azure DevOps
---

## azure-pipeline

These tools start and monitor CI/CD pipelines in Azure DevOps (ADO).

- `azure-pipeline-trigger pipelineId=<id>` starts a pipeline run and returns `{run_id, status, url}`.
- `azure-pipeline-get run_id=<id>` returns run details (status, stages, and logs URL).
- `azure-pipeline-list` lists all pipelines in the configured project.
- `azure-pipeline-status run_id=<id>` returns only the current run status (`inProgress|succeeded|failed|canceled`).
- `azure-pipeline-history pipelineId=<id>` lists recent pipeline runs with timestamps and results.
- `azure-pipeline-cancel run_id=<id>` stops a run in progress.
- `azure-pipeline-retry run_id=<id>` starts a new run for a failed pipeline with the same parameters.

## azure-pipeline-parameters

- `azure-pipeline-trigger`: requires `pipelineId` (integer). Optional `branch` defaults to the main branch. Optional `variables` accepts key/value pairs.
- `azure-pipeline-get`, `azure-pipeline-status`, `azure-pipeline-cancel`, `azure-pipeline-retry`: require `run_id`.
- `azure-pipeline-list`: no required parameters. Optional `folder` filters by ADO folder.
- `azure-pipeline-history`: requires `pipelineId`. Optional `limit` defaults to 10. Optional `branch` filters by branch.

## azure-pipeline-example

```text
# List project pipelines
azure-pipeline-list
# Returns: [{id:1, name:"ukar-core-ci"}, {id:2, name:"ukar-core-deploy"}, ...]

# Start deploy pipeline for dev
azure-pipeline-trigger pipelineId=2 branch="dev" variables={"TARGET_ENV":"dev"}

# Check status
azure-pipeline-status run_id=456

# Get run history
azure-pipeline-history pipelineId=2 limit=5

# Cancel active run
azure-pipeline-cancel run_id=456

# Retry failed pipeline
azure-pipeline-retry run_id=455
# Returns: {run_id:457, status:"inProgress"} - new run with same parameters
```

Example output from `azure-pipeline-trigger`: `{run_id:456, status:"inProgress", url:"https://dev.azure.com/..."}`.

## azure-pipeline-errors

- `azure-pipeline-trigger` with a missing `pipelineId` returns 404.
- `azure-pipeline-trigger` with a missing `branch` returns 400.
- `azure-pipeline-cancel` on a finished run returns 422 `"run is not in progress"`.
- `azure-pipeline-retry` on an `inProgress` run returns 422 `"cannot retry running pipeline"`.
- `azure-pipeline-get` with a missing `run_id` returns 404.
- `azure-pipeline-history` for a pipeline with no runs returns an empty list, not an error.

## azure-pipeline-antipatterns

- Do not run `azure-pipeline-retry` before you find the failure cause. Read the logs URL from `azure-pipeline-get` first.
- Do not start a production pipeline with `azure-pipeline-trigger` before reviewers approve and merge the PR.
- Do not run `azure-pipeline-cancel` during deploy stages. Cancellation can leave the environment inconsistent. Wait and run a rollback if needed.
- Do not put secrets in trigger `variables`. Store secrets in the ADO pipeline definition instead.
