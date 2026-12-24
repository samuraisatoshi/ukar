package icgapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// DeployFormat is the output format for generated deploy scripts.
type DeployFormat string

const (
	FormatCloudBuild DeployFormat = "cloudbuild"
	FormatShell      DeployFormat = "shell"
	FormatGcloud     DeployFormat = "gcloud"
)

// ErrInvalidFormat is returned when an unsupported output_format is requested.
var ErrInvalidFormat = errors.New("icg: output_format must be cloudbuild, shell, or gcloud")

// DeployScriptResult holds the generated artifacts.
type DeployScriptResult struct {
	Files     []string `json:"files_written"`
	OutputDir string   `json:"output_dir"`
	Format    string   `json:"format"`
	GraphHash string   `json:"graph_hash"`
}

// DeployScriptGen generates deploy scripts for the given env and format.
func (s *Service) DeployScriptGen(ctx context.Context, workspaceID, env string, format DeployFormat) (DeployScriptResult, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return DeployScriptResult{}, err
	}
	if env == "" {
		return DeployScriptResult{}, fmt.Errorf("icg: env is required")
	}
	switch format {
	case FormatCloudBuild, FormatShell, FormatGcloud:
	default:
		return DeployScriptResult{}, ErrInvalidFormat
	}

	entities, err := s.store.ListEntities(ctx, workspaceID, env, "", "")
	if err != nil {
		return DeployScriptResult{}, fmt.Errorf("icg: list entities: %w", err)
	}
	gHash := graphHash(entities)

	outDir := filepath.Join("generated", "deploy", workspaceID, env)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return DeployScriptResult{}, fmt.Errorf("icg: create output dir: %w", err)
	}

	header := deployScriptHeader(env, format, gHash)

	var files []string

	switch format {
	case FormatCloudBuild:
		path, err := writeFile(outDir, "cloudbuild.yaml", header+buildCloudBuildYAML(env))
		if err != nil {
			return DeployScriptResult{}, err
		}
		files = append(files, path)
	case FormatShell:
		path, err := writeFile(outDir, "deploy.sh", header+buildShellScript(env))
		if err != nil {
			return DeployScriptResult{}, err
		}
		if err := os.Chmod(path, 0o755); err != nil {
			return DeployScriptResult{}, err
		}
		files = append(files, path)
	case FormatGcloud:
		params := filterByType(entities, "config_param")
		path, err := writeFile(outDir, "gcloud-seed.sh", header+buildGcloudScript(env, params))
		if err != nil {
			return DeployScriptResult{}, err
		}
		if err := os.Chmod(path, 0o755); err != nil {
			return DeployScriptResult{}, err
		}
		files = append(files, path)
	}

	return DeployScriptResult{
		Files:     files,
		OutputDir: outDir,
		Format:    string(format),
		GraphHash: gHash,
	}, nil
}

// ─── generators ───────────────────────────────────────────────────────────────

func buildCloudBuildYAML(env string) string {
	// Destroy-guard runs for every env, not just prod: Cloud Build is a
	// non-interactive pipeline (no terminal to ask a human for
	// confirmation), so an automatic abort-on-destroy is the only review
	// gate available here — unlike the shell format, which can and does
	// ask a human directly (see buildShellScript).
	// gcp_project_id is the one global, invariant deploy parameter: it belongs
	// to the Terraform provider (see provider.tf), never hardcoded into a
	// resource. _GCP_PROJECT_ID is a Cloud Build substitution, filled in at
	// trigger/submit time — change it and every resource that depends on it
	// updates automatically, without touching any generated file.
	destroyGuard := fmt.Sprintf(`
  # destroy-guard: abort if the plan includes any destroy — no human in the
  # loop to confirm in a Cloud Build pipeline, so this is the only review gate
  - name: 'hashicorp/terraform'
    entrypoint: sh
    dir: 'generated/terraform/%s'
    args:
      - '-c'
      - |
        terraform plan -no-color -var="gcp_project_id=${_GCP_PROJECT_ID}" -out=${_ENV}.tfplan 2>&1 | tee /tmp/plan.txt
        if grep -q 'to destroy' /tmp/plan.txt; then
          echo 'ERROR: destroy detected — aborting (review the plan manually)'; exit 1
        fi
`, env)
	return fmt.Sprintf(`steps:
  # Step 0: gate-check — abort if violations
  - name: 'curlimages/curl'
    entrypoint: sh
    args:
      - '-c'
      - |
        result=$(curl -sf -X POST http://localhost:6583/tools/icg.gate-check \
          -H 'Content-Type: application/json' \
          -d '{"env":"%s"}')
        echo "$result"
        echo "$result" | grep -q '"ok":true' || (echo 'gate-check failed'; exit 1)
  # Step 1: terraform init
  - name: 'hashicorp/terraform'
    args: ['init']
    dir: 'generated/terraform/%s'
  # Step 2: terraform plan (always — this is the only review gate Cloud Build has)%s
  # Step 3: terraform apply — the saved plan from Step 2, never a bare apply
  - name: 'hashicorp/terraform'
    args: ['apply', '-auto-approve', '${_ENV}.tfplan']
    dir: 'generated/terraform/%s'
  # Step 4: icg-sync
  - name: 'gcr.io/cloud-builders/gcloud'
    args: ['builds', 'submit', '--no-source', '--substitutions=_ENV=%s']
  # Step 5: compliance eval
  - name: 'curlimages/curl'
    entrypoint: sh
    args:
      - '-c'
      - |
        curl -sf -X POST http://localhost:6583/tools/icg.compliance-eval \
          -H 'Content-Type: application/json' \
          -d '{"env":"%s"}'
substitutions:
  _ENV: %s
  _GCP_PROJECT_ID: ""  # required — set via --substitutions=_GCP_PROJECT_ID=<project> at submit/trigger time
`, env, env, destroyGuard, env, env, env, env)
}

func buildShellScript(env string) string {
	// prod gets an extra, automatic abort-on-destroy on top of the human
	// confirmation every env already gets below — belt and suspenders for
	// the one environment where a destroy is most costly to get wrong.
	destroyGuard := ""
	if env == "prod" {
		destroyGuard = `
echo "Checking for destroys in prod..."
if grep -q 'to destroy' /tmp/tfplan-${ENV}.txt; then
  echo "ERROR: destroy detected in prod — aborting"
  exit 1
fi
`
	}
	return fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail

ENV="%s"
ICG_API="${ICG_API:-http://localhost:6583}"

# gcp_project_id is the one global, invariant deploy parameter: it belongs to
# the Terraform provider (see provider.tf), never hardcoded into a resource.
# It is filled in here, at apply time — change it and every resource that
# depends on it updates automatically, without touching any generated file.
if [[ -z "${GCP_PROJECT_ID:-}" ]]; then
  echo "ERROR: GCP_PROJECT_ID must be set (the GCP project this env deploys into)" >&2
  exit 1
fi

# Step 0: gate-check
result=$(curl -sf -X POST "${ICG_API}/tools/icg.gate-check" \
  -H 'Content-Type: application/json' \
  -d "{\"env\":\"${ENV}\"}") || { echo 'gate-check request failed'; exit 1; }
echo "${result}" | grep -q '"ok":true' || { echo 'gate-check: violations detected'; exit 1; }

# Step 1: terraform init
cd "generated/terraform/${ENV}"
terraform init

# Step 2: terraform plan — saved to a file, never applied blind. This is the
# review gate: read the output below before answering the prompt.
terraform plan -no-color -var="gcp_project_id=${GCP_PROJECT_ID}" -out=tfplan | tee "/tmp/tfplan-${ENV}.txt"
%s
echo
read -r -p "Apply this plan? [y/N] " confirm
case "${confirm}" in
  y|Y|yes|YES) ;;
  *) echo "Aborted — plan left at generated/terraform/${ENV}/tfplan for inspection."; exit 1 ;;
esac

# Step 3: terraform apply — the exact plan reviewed above, never a bare apply
terraform apply tfplan

# Step 4: icg-sync
curl -sf -X POST "${ICG_API}/tools/icg.sync" \
  -H 'Content-Type: application/json' \
  -d "{\"env\":\"${ENV}\"}" || true

# Step 5: compliance eval
curl -sf -X POST "${ICG_API}/tools/icg.compliance-eval" \
  -H 'Content-Type: application/json' \
  -d "{\"env\":\"${ENV}\"}"
`, env, destroyGuard)
}

func buildGcloudScript(env string, params []icg.Entity) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail

ENV="%s"
PROJECT="${GCP_PROJECT:-$(gcloud config get-value project)}"

echo "Seeding Parameter Manager for env=${ENV}"
`, env))
	for _, p := range params {
		var meta map[string]any
		_ = json.Unmarshal(p.Metadata, &meta)
		val, _ := meta["value"].(string)
		b.WriteString(fmt.Sprintf(
			`gcloud secrets create "%s" --project="${PROJECT}" --replication-policy=automatic 2>/dev/null || true\n`,
			p.Name,
		))
		if val != "" {
			b.WriteString(fmt.Sprintf(
				`printf '%%s' '%s' | gcloud secrets versions add "%s" --project="${PROJECT}" --data-file=-\n`,
				val, p.Name,
			))
		}
	}
	if len(params) == 0 {
		b.WriteString("echo 'No config_param entities found for this env — nothing to seed'\n")
	}
	return b.String()
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func deployScriptHeader(env string, format DeployFormat, hash string) string {
	return fmt.Sprintf("# GENERATED by icg.deploy-script-gen — env=%s format=%s graph_hash=%s\n# DO NOT EDIT MANUALLY\n",
		env, format, hash)
}

func writeFile(dir, name, content string) (string, error) {
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("icg: write %s: %w", name, err)
	}
	return path, nil
}

func filterByType(entities []icg.Entity, typeID string) []icg.Entity {
	var out []icg.Entity
	for _, e := range entities {
		if e.TypeID == typeID {
			out = append(out, e)
		}
	}
	return out
}
