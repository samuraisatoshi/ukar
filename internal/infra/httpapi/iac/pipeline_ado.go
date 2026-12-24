package iachttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type pipelineGenerateADOReq struct {
	WorkspaceDir   string   `json:"workspace_dir"`
	Domains        []string `json:"domains,omitempty"`          // IaC domain names to include; empty = auto-detect
	Branch         string   `json:"branch,omitempty"`           // trigger branch (default: main)
	Pool           string   `json:"pool,omitempty"`             // agent pool (default: ubuntu-latest)
	TerraformVer   string   `json:"terraform_version,omitempty"` // default: 1.7.0
	OutputFile     string   `json:"output_file,omitempty"`      // default: azure-pipelines-iac.yml
}

type pipelineGenerateADOResp struct {
	PipelineYAML string `json:"pipeline_yaml"`
	Path         string `json:"path"`
}

// handlePipelineGenerateADO generates an Azure DevOps pipeline YAML for
// Terraform IaC operations (plan + apply) based on the workspace structure.
func (h *IaCHandlers) handlePipelineGenerateADO(w http.ResponseWriter, r *http.Request) {
	var req pipelineGenerateADOReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceDir == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_dir is required")
		return
	}

	// Apply defaults.
	if req.Branch == "" {
		req.Branch = "main"
	}
	if req.Pool == "" {
		req.Pool = "ubuntu-latest"
	}
	if req.TerraformVer == "" {
		req.TerraformVer = "1.7.0"
	}
	if req.OutputFile == "" {
		req.OutputFile = "azure-pipelines-iac.yml"
	}

	// Auto-detect domains if not provided.
	domains := req.Domains
	if len(domains) == 0 {
		domains = detectIaCDomains(req.WorkspaceDir)
	}

	yaml := renderADOPipelineYAML(req, domains)

	outPath := filepath.Join(req.WorkspaceDir, req.OutputFile)
	if err := os.WriteFile(outPath, []byte(yaml), 0o644); err != nil { //nolint:gosec
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("write pipeline file: %v", err))
		return
	}

	rel, _ := filepath.Rel(req.WorkspaceDir, outPath)
	httputil.WriteJSON(w, http.StatusOK, pipelineGenerateADOResp{PipelineYAML: yaml, Path: rel})
}

// detectIaCDomains walks workspace_dir/terraform/ for subdirectories that
// contain at least one .tf file, treating each as an IaC domain.
func detectIaCDomains(workspaceDir string) []string {
	tfRoot := filepath.Join(workspaceDir, "terraform")
	entries, err := os.ReadDir(tfRoot)
	if err != nil {
		return []string{"default"}
	}
	var domains []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		subs, _ := filepath.Glob(filepath.Join(tfRoot, e.Name(), "*.tf"))
		if len(subs) > 0 {
			domains = append(domains, e.Name())
		}
	}
	if len(domains) == 0 {
		return []string{"default"}
	}
	return domains
}

// renderADOPipelineYAML produces a deterministic ADO pipeline YAML with
// trigger, pool, and per-domain plan+apply stages.
func renderADOPipelineYAML(req pipelineGenerateADOReq, domains []string) string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf(`trigger:
  branches:
    include:
      - %s

pool:
  vmImage: %q

variables:
  TF_VERSION: %q
  TF_ROOT: $(Build.SourcesDirectory)/terraform

stages:
`, req.Branch, req.Pool, req.TerraformVer))

	for _, domain := range domains {
		stageName := strings.ReplaceAll(asciiTitle(domain), "-", "_")
		sb.WriteString(fmt.Sprintf(`- stage: Plan_%s
  displayName: "Terraform Plan — %s"
  jobs:
    - job: plan
      steps:
        - task: TerraformInstaller@0
          inputs:
            terraformVersion: $(TF_VERSION)
        - script: |
            cd $(TF_ROOT)/%s
            terraform init -input=false
            terraform plan -out=tfplan -input=false
          displayName: "Plan %s"
          env:
            ARM_USE_OIDC: true

- stage: Apply_%s
  displayName: "Terraform Apply — %s"
  dependsOn: Plan_%s
  condition: and(succeeded(), eq(variables['Build.SourceBranch'], 'refs/heads/%s'))
  jobs:
    - deployment: apply
      environment: %s
      strategy:
        runOnce:
          deploy:
            steps:
              - task: TerraformInstaller@0
                inputs:
                  terraformVersion: $(TF_VERSION)
              - script: |
                  cd $(TF_ROOT)/%s
                  terraform apply -auto-approve tfplan
                displayName: "Apply %s"
                env:
                  ARM_USE_OIDC: true

`, stageName, domain,
		domain, domain,
		stageName, domain, stageName, req.Branch,
		domain,
		domain, domain))
	}

	return sb.String()
}

// asciiTitle uppercases the first letter of each word (ASCII only).
func asciiTitle(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}
