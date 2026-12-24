---
title: "pipeline-core - generic Ukar pipeline activation cancellation and versioning"
domain: tools
tags: [pipeline, activate, cancel, retry, query, version, ukar-infra]
related_tools: [pipeline_activate, pipeline_cancel, pipeline_init, pipeline_query, pipeline_retry, pipeline_version-bump]
search_phrases:
  - how to initialize or activate a generic Ukar pipeline
  - how to cancel or retry an Ukar pipeline run
  - how to query status and history of a generic pipeline
  - how to bump the version of an Ukar pipeline
  - difference between generic pipeline and deploy pipeline in Ukar
  - how to list active pipelines in an Ukar workspace
---

## pipeline-core

The generic Ukar pipeline (`pipeline_` prefix) orchestrates internal workloads. It differs from `deploy_pipeline-*`, which handles service deployments.

- `pipeline_init workspaceId="W" name="<name>" spec=<obj>` creates the pipeline definition with steps, triggers, and params.
- `pipeline_activate workspaceId="W" pipeline="<name>"` sets the pipeline state to `active` so it accepts triggers.
- `pipeline_cancel workspaceId="W" run_id="<id>"` cancels a running execution.
- `pipeline_query workspaceId="W" pipeline="<name>"` returns current status, run history, and configuration.
- `pipeline_retry workspaceId="W" run_id="<id>"` runs a failed execution again with the same input.
- `pipeline_version-bump workspaceId="W" pipeline="<name>" bump="<major|minor|patch>"` increments the semantic version without reactivating the pipeline.

## pipeline-core-parameters

- `pipeline_init`: `workspaceId`, `name`, and `spec` (object with `steps`, `trigger`, `params`) are mandatory.
- `pipeline_activate`: `workspaceId` and `pipeline` (name) are mandatory.
- `pipeline_cancel` and `pipeline_retry`: `workspaceId` and `run_id` are mandatory.
- `pipeline_query`: `workspaceId` and `pipeline` are mandatory. `limit` is optional and sets the history size (default `10`).
- `pipeline_version-bump`: `workspaceId`, `pipeline`, and `bump` (`major`, `minor`, or `patch`) are mandatory.

## pipeline-core-example

```text
# initialize a repository analysis pipeline
pipeline_init workspaceId="UKAR" name="repo-analysis" spec={"steps":["domainmap_analyze","rag_oracle-index"],"trigger":"manual","params":{"target":"."}}

# activate the pipeline
pipeline_activate workspaceId="UKAR" pipeline="repo-analysis"

# query status and history
pipeline_query workspaceId="UKAR" pipeline="repo-analysis"
# returns: {status:"active", version:"1.0.0", runs:[{run_id:"run-abc", status:"succeeded"}, ...]}

# retry a failed run
pipeline_retry workspaceId="UKAR" run_id="run-xyz"

# cancel a running execution
pipeline_cancel workspaceId="UKAR" run_id="run-abc"

# bump version after updating the spec
pipeline_version-bump workspaceId="UKAR" pipeline="repo-analysis" bump="minor"
# returns: {pipeline:"repo-analysis", version:"1.1.0"}
```

## pipeline-core-errors

- `pipeline_init` with an existing `name`: returns `409` `"pipeline already exists, use pipeline_version-bump to update"`.
- `pipeline_activate` with an invalid spec: returns `422` `"invalid pipeline spec"`.
- `pipeline_cancel` on a finished run: returns `422` `"run is not in progress"`.
- `pipeline_retry` on a run with status `inProgress`: returns `422`.
- `pipeline_version-bump` on a missing pipeline: returns `404`.
- `pipeline_query` on a missing pipeline: returns `404`.

## pipeline-core-antipatterns

- Do not confuse `pipeline_*` (generic Ukar pipeline) with `deploy_pipeline-*` (service deploy lifecycle) or `azure-pipeline-*` (ADO CI/CD).
- Do not call `pipeline_init` to recreate an existing pipeline. Call `pipeline_version-bump` to update the definition and keep run history.
- Do not run `pipeline_cancel` during critical indexing steps. Partial state can corrupt indexes. Wait for completion, then retry if needed.
- Do not run `pipeline_activate` before testing the spec manually. Invalid steps fail silently on trigger.
