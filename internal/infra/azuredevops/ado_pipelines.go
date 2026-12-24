package azuredevops

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ── DTOs ─────────────────────────────────────────────────────────────────────

// PipelineGenerateReq holds parameters for pipeline YAML generation.
type PipelineGenerateReq struct {
	WorkspaceDir  string // target directory for output files
	WorkspaceName string // used in Variable Group name and comments
	Stack         string // e.g. "typescript-plugin", "go", "python"
	DeployTarget  string // e.g. "gcp-cloud-run", "aws-ecs", "" = none
	CardID        string // optional kanban card reference
}

// PipelineGenerateResult reports what was written.
type PipelineGenerateResult struct {
	BranchFilePath  string
	ReleaseFilePath string
	SetupInstructions string
}

// PipelinesService generates Azure DevOps pipeline YAML files.
// No ADO REST calls are made — this is a pure local generator.
type PipelinesService struct{}

// NewPipelinesService constructs a PipelinesService.
func NewPipelinesService() *PipelinesService { return &PipelinesService{} }

// Generate writes branch and release pipeline YAML to req.WorkspaceDir and
// returns the file paths plus Variable Group setup instructions.
func (s *PipelinesService) Generate(req PipelineGenerateReq) (*PipelineGenerateResult, error) {
	if req.WorkspaceDir == "" {
		return nil, fmt.Errorf("ado.pipelines: workspace_dir is required")
	}
	if req.Stack == "" {
		req.Stack = "go"
	}
	if req.WorkspaceName == "" {
		req.WorkspaceName = filepath.Base(req.WorkspaceDir)
	}

	branchYAML := buildBranchPipeline(req.Stack)
	releaseYAML := buildReleasePipeline(req.Stack, req.WorkspaceName, req.DeployTarget, req.CardID)

	branchPath := filepath.Join(req.WorkspaceDir, "azure-pipelines-branch.yml")
	releasePath := filepath.Join(req.WorkspaceDir, "azure-pipelines.yml")

	if err := os.WriteFile(branchPath, []byte(branchYAML), 0o644); err != nil {
		return nil, fmt.Errorf("ado.pipelines: write branch YAML: %w", err)
	}
	if err := os.WriteFile(releasePath, []byte(releaseYAML), 0o644); err != nil {
		return nil, fmt.Errorf("ado.pipelines: write release YAML: %w", err)
	}

	return &PipelineGenerateResult{
		BranchFilePath:    branchPath,
		ReleaseFilePath:   releasePath,
		SetupInstructions: buildSetupInstructions(req.WorkspaceName, req.DeployTarget),
	}, nil
}

// ── YAML builders ─────────────────────────────────────────────────────────────

func buildBranchPipeline(stack string) string {
	gates := []string{"analyze", "lint", "test", "build"}
	steps := buildGateSteps(stack, gates)
	return strings.Join([]string{
		"trigger:",
		"  branches:",
		"    include:",
		"      - 'feature/*'",
		"      - 'feat/*'",
		"",
		"pool:",
		"  vmImage: ubuntu-latest",
		"",
		"steps:",
		installDaggerStep(),
		steps,
		"",
	}, "\n")
}

func buildReleasePipeline(stack, workspaceName, deployTarget, cardID string) string {
	gates := []string{"analyze", "lint", "test", "build", "tag", "publish", "deploy", "verify"}
	steps := buildGateSteps(stack, gates)
	varGroup := workspaceName + "-Secrets"

	lines := []string{
		"trigger:",
		"  branches:",
		"    include:",
		"      - main",
		"      - master",
		"",
		"variables:",
		"  - group: " + varGroup,
	}
	if cardID != "" {
		lines = append(lines, "  - name: UKAR_CARD_ID", "    value: "+cardID)
	}
	lines = append(lines,
		"",
		"pool:",
		"  vmImage: ubuntu-latest",
		"",
		"steps:",
		installDaggerStep(),
		steps,
		"",
	)
	if deployTarget != "" {
		lines = append(lines,
			"# Variable Group '"+varGroup+"' must contain the credentials",
			"# listed in the setup instructions (see ado.pipelines-generate output).",
			"",
		)
	}
	return strings.Join(lines, "\n")
}

func installDaggerStep() string {
	return strings.Join([]string{
		"  - script: >",
		"      curl -fsSL https://dl.dagger.io/dagger/install.sh | sh &&",
		"      sudo mv /tmp/dagger /usr/local/bin/",
		"    displayName: Install Dagger",
	}, "\n")
}

func buildGateSteps(stack string, gates []string) string {
	var b strings.Builder
	for _, gate := range gates {
		label := strings.ToUpper(gate[:1]) + gate[1:]
		fmt.Fprintf(&b, "  - script: dagger call %s-%s --source=.\n", stack, gate)
		fmt.Fprintf(&b, "    displayName: %s\n", label)
	}
	return strings.TrimRight(b.String(), "\n")
}

// ── Setup instructions ─────────────────────────────────────────────────────────

// deployTargetVars maps deploy target → required Variable Group entries.
var deployTargetVars = map[string][]string{
	"gcp-cloud-run": {
		"GCP_PROJECT_ID  — Google Cloud project ID",
		"GCP_REGION      — Cloud Run region (e.g. us-central1)",
		"GCP_SERVICE_NAME — Cloud Run service name",
		"GCP_SA_KEY_JSON — Service Account key JSON (secret)",
	},
	"aws-ecs": {
		"AWS_ACCESS_KEY_ID     — AWS access key ID",
		"AWS_SECRET_ACCESS_KEY — AWS secret access key (secret)",
		"AWS_REGION            — AWS region",
		"ECS_CLUSTER           — ECS cluster name",
		"ECS_SERVICE           — ECS service name",
		"CONTAINER_IMAGE       — Docker image URI",
	},
	"azure-container-apps": {
		"AZURE_SUBSCRIPTION_ID     — Azure subscription ID",
		"AZURE_RESOURCE_GROUP      — Azure resource group",
		"AZURE_CONTAINER_APP_NAME  — Container App name",
		"AZURE_REGISTRY_SERVER     — Container registry host",
		"AZURE_REGISTRY_USERNAME   — Registry username / SP client ID",
		"AZURE_REGISTRY_PASSWORD   — Registry password / SP secret (secret)",
		"CONTAINER_IMAGE           — Full image URI with tag",
	},
	"docker-registry": {
		"REGISTRY_HOST     — Docker registry host",
		"REGISTRY_USERNAME — Registry username",
		"REGISTRY_PASSWORD — Registry password / token (secret)",
		"IMAGE_NAME        — Image name with tag",
	},
}

func buildSetupInstructions(workspaceName, deployTarget string) string {
	varGroup := workspaceName + "-Secrets"
	base := []string{
		"Create Variable Group '" + varGroup + "' in Azure DevOps:",
		"  Pipelines → Library → + Variable group",
		"  Name: " + varGroup,
	}

	if deployTarget == "" || deployTarget == "none" {
		base = append(base, "  No secrets required for deploy target 'none'.")
		return strings.Join(base, "\n")
	}

	vars, ok := deployTargetVars[deployTarget]
	if !ok {
		base = append(base, "  Add credentials for deploy target '"+deployTarget+"'.")
		return strings.Join(base, "\n")
	}

	base = append(base, "  Variables for deploy target '"+deployTarget+"':")
	for _, v := range vars {
		base = append(base, "    "+v)
	}
	base = append(base,
		"  Mark secret variables as 'Secret' using the lock icon.",
		"  Link this Variable Group to both pipeline definitions.",
	)
	return strings.Join(base, "\n")
}
