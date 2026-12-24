---
title: "deploy-pipeline - lifecycle of deploy pipelines in Ukar"
domain: tools
tags: [deploy, pipeline, promote, rollback, retry, history, ukar-infra]
related_tools: [deploy_pipeline-init, deploy_pipeline-status, deploy_pipeline-history, deploy_pipeline-promote, deploy_pipeline-retry, deploy_pipeline-rollback]
search_phrases:
  - how to initialize a deploy pipeline in Ukar
  - how to check status or history of a deploy pipeline
  - how to promote a build from dev to staging or production
  - how to roll back a failed deploy in Ukar
  - how to retry a failed deploy pipeline
  - what the deploy pipeline lifecycle is in Ukar
---

## deploy-pipeline

Ukar deploy pipelines coordinate a build from creation through environment promotion.
- `deploy_pipeline-init` creates a pipeline for a service and environment. It returns `{pipeline_id, status:"pending"}`.
- `deploy_pipeline-status` returns the current state: `pending`, `running`, `succeeded`, `failed`, or `rolled_back`.
- `deploy_pipeline-history` lists recent pipelines for a service with timestamps and statuses.
- `deploy_pipeline-promote` promotes a succeeded pipeline artifact to a higher environment, such as `dev -> staging -> prd`.
- `deploy_pipeline-retry` reruns a failed pipeline from the failure step. It is idempotent.
- `deploy_pipeline-rollback` reverts the environment to the previous succeeded pipeline state.

## deploy-pipeline-parameters

- `deploy_pipeline-init`: requires `workspaceId`, `service`, and `env`. Optional `image_tag` defaults to `latest`. Accepts optional `dry_run` boolean.
- `deploy_pipeline-status`, `deploy_pipeline-retry`, `deploy_pipeline-rollback`: require `pipeline_id`.
- `deploy_pipeline-history`: requires `workspaceId` and `service`. Optional `limit` defaults to `10`. Optional `env` filters results.
- `deploy_pipeline-promote`: requires `pipeline_id` and `target_env`. Optional `force` boolean bypasses promotion gates and requires justification.

## deploy-pipeline-example

```
# Initialize a deploy pipeline
deploy_pipeline-init workspaceId="UKAR" service="ukar-core" env="dev"
# Returns: {pipeline_id: "pipe-abc123", status: "pending"}

# Check status
deploy_pipeline-status pipeline_id="pipe-abc123"
# Returns: {pipeline_id: "pipe-abc123", status: "running", current_step: "deploy_gate-pass", started_at: "..."}

# List pipeline history
deploy_pipeline-history workspaceId="UKAR" service="ukar-core" env="dev" limit=5

# Promote to staging after dev succeeds
deploy_pipeline-promote pipeline_id="pipe-abc123" target_env="staging"

# Retry after failure
deploy_pipeline-retry pipeline_id="pipe-abc123"

# Roll back to previous version
deploy_pipeline-rollback pipeline_id="pipe-abc123"
# Returns: {pipeline_id: "pipe-abc123", rolled_back_to: "pipe-prev456", status: "rolled_back"}
```

## deploy-pipeline-errors

- `deploy_pipeline-init` without a saved manifest returns 422 `"manifest not found, save manifest first"`.
- `deploy_pipeline-promote` on a non-`succeeded` pipeline returns 422 `"pipeline must succeed before promotion"`.
- `deploy_pipeline-promote` with a blocking gate returns 423 `"promotion gate blocked"`. Run `deploy_gate-list` to inspect gates.
- `deploy_pipeline-rollback` without a previous succeeded pipeline returns 422 `"no previous successful pipeline"`.
- `deploy_pipeline-retry` on a `succeeded` pipeline returns 422 `"cannot retry succeeded pipeline"`.

## deploy-pipeline-antipatterns

- Do not run `deploy_pipeline-promote force=true` in production without explicit approval. Promotion gates enforce compliance.
- Do not confuse `deploy_pipeline-retry` with `deploy_pipeline-init`. Retry reuses the original artifact and context; init creates a new pipeline.
- Do not run `deploy_pipeline-rollback` without checking live environment state. Manual changes can conflict with rollback.
- Do not poll pipelines in a tight manual loop. Use `deploy_pipeline-status` or wait for gate events before promotion.
