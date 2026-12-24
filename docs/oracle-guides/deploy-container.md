---
title: "deploy-container — generate deploy artifacts and run deploy containers"
domain: tools
tags: [deploy, container, cloudrun, generate, push, pipeline, viz, ukar-infra]
related_tools: [deploy_viz-gate-dashboard, deploy_viz-pipeline-topology, deploy_generate-manifest, deploy_generate-pipeline, deploy_shell-generate, deploy-cloudrun-spec, deploy-container-generate, deploy-container-push, deploy-container-run]
search_phrases:
  - how to generate a deploy manifest or pipeline automatically in Ukar
  - how to build and push a container image for deployment
  - how to run a deploy container locally in Ukar
  - how to generate a Cloud Run spec for an Ukar service
  - how to visualize pipeline topology or deploy gate dashboards
  - how to generate a deploy shell script for a service
---

## deploy-container

These `ukar-infra` tools generate deploy artifacts and run deploy containers.

### Visualization

- `deploy_viz-gate-dashboard`: renders an HTML or Markdown dashboard with status for all active gates per pipeline.
- `deploy_viz-pipeline-topology`: renders the service deploy dependency graph.

### Artifact generation

- `deploy_generate-manifest`: generates the canonical YAML manifest from the current PostgreSQL manifest state.
- `deploy_generate-pipeline`: generates the Azure DevOps or Cloud Build pipeline YAML from the manifest.
- `deploy_shell-generate`: generates `deploy.sh` with the `gcloud` or `az` commands for the target environment.

### Cloud Run and containers

- `deploy-cloudrun-spec`: generates a Cloud Run JSON spec ready for `gcloud run deploy`.
- `deploy-container-generate`: builds the service Docker image using Cloud Build or a buildpack.
- `deploy-container-push`: pushes the image to the registry (GCR or Artifact Registry).
- `deploy-container-run`: runs the container locally for pre-deploy validation.

## deploy-container-parameters

- `deploy_viz-gate-dashboard` and `deploy_viz-pipeline-topology`: mandatory `workspaceId`. Optional `format` (`markdown` or `html`; default `markdown`).
- `deploy_generate-manifest`, `deploy_generate-pipeline`, and `deploy_shell-generate`: mandatory `workspaceId` and `service`. Optional `output_path` (default: `deploy/<service>/`).
- `deploy-cloudrun-spec`: mandatory `workspaceId`, `service`, and `env`.
- `deploy-container-generate`: mandatory `workspaceId` and `service`. Optional `tag` (default: `git-<sha>`).
- `deploy-container-push`: mandatory `workspaceId`, `service`, and `tag`. Optional `registry` (defaults to the manifest registry).
- `deploy-container-run`: mandatory `workspaceId`, `service`, and `env`. Optional `port` (defaults to the manifest port).

## deploy-container-example

```
# Gate dashboard
deploy_viz-gate-dashboard workspaceId="UKAR"
# Returns Markdown table: pipeline x gate x status

# Deploy topology
deploy_viz-pipeline-topology workspaceId="UKAR"

# Generate YAML manifest
deploy_generate-manifest workspaceId="UKAR" service="ukar-core"
# Creates: deploy/ukar-core/manifest.yaml

# Generate Cloud Build pipeline
deploy_generate-pipeline workspaceId="UKAR" service="ukar-core"
# Creates: deploy/ukar-core/cloudbuild.yaml

# Generate shell script
deploy_shell-generate workspaceId="UKAR" service="ukar-core"
# Creates: deploy/ukar-core/deploy.sh

# Generate Cloud Run spec
deploy-cloudrun-spec workspaceId="UKAR" service="ukar-core" env="staging"
# Returns JSON ready for: gcloud run services replace spec.json

# Build and push image
deploy-container-generate workspaceId="UKAR" service="ukar-core" tag="v1.3.0"
deploy-container-push workspaceId="UKAR" service="ukar-core" tag="v1.3.0"

# Run locally for validation
deploy-container-run workspaceId="UKAR" service="ukar-core" env="dev"
```

## deploy-container-errors

- `deploy_generate-manifest` with no saved manifest in PostgreSQL returns HTTP 404.
- `deploy-container-generate` with no configured Dockerfile or buildpack returns HTTP 422: `"no build strategy defined"`.
- `deploy-container-push` with a missing tag (image not built) returns HTTP 404.
- `deploy-container-push` without registry credentials returns HTTP 401.
- `deploy-container-run` with a port conflict returns HTTP 409: `"port already in use"`.
- `deploy-cloudrun-spec` with an `env` that has no cloud project returns HTTP 422: `"no cloud project for env, use workspace_cloud-project-add"`.

## deploy-container-antipatterns

- Do not use `deploy-container-run` to replace integration tests. It validates basic startup only and does not replicate production networks or secrets.
- Do not skip `deploy-container-generate` before `deploy-container-push`. A push without a build fails or pushes a stale image.
- Do not edit files from `deploy_generate-pipeline` by hand. Every call overwrites the file. Put customizations in the PostgreSQL manifest.
- Do not call `deploy_viz-gate-dashboard` in a loop. It renders Markdown on each call. Save the output if you need history.
