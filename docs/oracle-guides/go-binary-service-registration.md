title: go binary service registration guide
namespace: oracle
tags: [go-binary, deploy-pipeline, manifest, preflight, workload-type]
domain: patterns
search_phrases:
  - go binary service registration deploy manifest pipeline workload-type
  - go binary deploy pipeline-init manifest-save generate-pipeline preflight gates
  - go binary deploy errors workload_type invalid preflight workspace_id required

## go-binary-service-registration
Register a Go binary service in Ukar with a saved deploy manifest and a gated deploy pipeline.
Use the `deploy` domain tools from `ukar-core`.
Set `workload_type` inside the manifest document.
The server checks `workload_type` against `cloud-run`, `go-binary`, and `static-site` with `ValidateWorkloadType` in `internal/domain/deploy/manifest.go`.
Follow this flow:

1. Save the manifest with `deploy.manifest-save`.
2. Create the pipeline with `deploy.pipeline-init`.
3. Advance the pipeline with `deploy.pipeline-promote` after all gates pass.
4. Run `deploy.preflight` to collect safety checks before promotion.

`deploy.pipeline-init` has no `type=go-binary` parameter.
`deploy.manifest-save` needs no separate `workload` object.
Put those details inside the `manifest` document.

## go-binary-pipeline-init
`deploy.pipeline-init` creates a pipeline run in `pending` state.
The handler `handlePipelineInit` in `internal/infra/httpapi/deploy/deploy.go` accepts `id`, `service`, optional `version`, and `env`.
Both `id` and `service` are mandatory.
If `id` or `service` is missing, the endpoint returns HTTP 400 with `id and service are required`.

The `version` field is optional.
The `env` field names the target environment, such as `staging` or `production`.
`deploy.pipeline-promote` advances the returned pipeline from `pending` to `running` to `promoted`.
Open gates block promotion.

## go-binary-manifest-save
`deploy.manifest-save` validates and saves the deploy manifest.
It accepts one parameter, `manifest`, a key-value object that describes the service.
`ValidateWorkloadType` checks the `workload_type` field inside `manifest`.
A value outside `cloud-run`, `go-binary`, and `static-site` returns HTTP 422 with `unknown workload_type "<value>" — valid values: cloud-run, go-binary, static-site`.

The server accepts an empty `workload_type`.
For a Go binary service, set `workload_type` to `go-binary`.
Manifest handlers mask secrets in `EnvVars` in responses.
The save operation returns `true` on success.

## go-binary-generate-pipeline
`deploy.generate-pipeline` creates a deterministic pipeline skeleton from the saved manifest.
It accepts `service` and `env`.
The handler `handleGeneratePipeline` requires `service`.
A missing `service` returns HTTP 400 with `service is required`.

The handler loads the manifest with `Manifest.Get` for the `service` and `env` pair.
It calls `RenderPipelineSkeleton` and returns the output in the `rendered` field.
Rendering uses the saved manifest.
Save the manifest again after you change `workload_type` or `EnvVars`, then generate the skeleton again.

## go-binary-deploy-preflight
`deploy.preflight` runs pre-deploy safety checks.
It returns HTTP 200 with `{ok, checks:[{name, status, detail}]}`.
Each `status` value is `ok`, `warn`, `fail`, or `skip`.
The only mandatory parameter is `workspace_id`.
A missing `workspace_id` returns HTTP 400 with `workspace_id is required`.

When you pass both `service` and `env`, the tool runs `manifest-validation` with `Manifest.Validate`.
Without both `service` and `env`, `manifest-validation` returns `skip` with detail `service and env not provided`.
When you pass `pipeline_id`, the tool runs `gate-check` with `Gate.Blocking`.
If gates block, `gate-check` returns `fail`.
Without `pipeline_id`, `gate-check` returns `skip`.
The top-level `ok` field is `false` if any check fails.

## errors-go-binary-registration
- Calling `deploy.pipeline-init` without `id` or `service` returns HTTP 400 `id and service are required`. Pass both values. This endpoint has no `type` parameter.
- Saving a manifest with an invalid `workload_type` returns HTTP 422 `unknown workload_type "<value>" — valid values: cloud-run, go-binary, static-site`. Use `go-binary` for Go binary services.
- Calling `deploy.generate-pipeline` without `service` returns HTTP 400 `service is required`.
- Calling `deploy.preflight` without `workspace_id` returns HTTP 400 `workspace_id is required`.
- Omitting `service`, `env`, or `pipeline_id` sets those checks to `skip` and causes no error.
