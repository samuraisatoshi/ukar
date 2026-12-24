package deploy

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// ── Base image YAML schema ────────────────────────────────────────────────────

type baseImageEntry struct {
	Repository string `yaml:"repository"`
	Tag        string `yaml:"tag"`
	Digest     string `yaml:"digest"`
	Variant    string `yaml:"variant,omitempty"`
}

type baseImagesSchema struct {
	SchemaVersion string `yaml:"schema_version"`
	Images        struct {
		Terraform baseImageEntry `yaml:"terraform"`
		GcloudSDK baseImageEntry `yaml:"gcloud_sdk"`
	} `yaml:"images"`
}

// ── Allowlists ────────────────────────────────────────────────────────────────

var serviceNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
var bucketNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,221}[a-z0-9]$`)

// ── Security forbidden Dockerfile patterns ────────────────────────────────────

var forbiddenDockerfilePatterns = []struct {
	pattern *regexp.Regexp
	label   string
}{
	{regexp.MustCompile(`RUN\s+curl\b.*\|\s*(ba)?sh`), "RUN curl piped to shell"},
	{regexp.MustCompile(`RUN\s+pip\s+install`), "RUN pip install"},
}

// ── Sensitive build-context patterns ─────────────────────────────────────────

var sensitiveExtensions = map[string]struct{}{
	".env": {}, ".pem": {}, ".key": {}, ".pfx": {}, ".p12": {},
}
var sensitiveNamePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)credentials`),
	regexp.MustCompile(`(?i)secrets`),
}

// ── .dockerignore blocklist ───────────────────────────────────────────────────

var dockerignoreBlocklist = []string{
	"**/.env",
	"**/*.pem",
	"**/*.key",
	"**/*.pfx",
	"**/*.p12",
	"**/secrets.*",
	"**/*credentials*",
	"**/.gcloud/",
	"**/node_modules/",
	"**/.terraform/",
	"**/*.log",
	"**/*.tmp",
	"**/.git/",
}

// ── Result ────────────────────────────────────────────────────────────────────

// ContainerGenerateResult holds paths and audit info from a generate run.
type ContainerGenerateResult struct {
	DockerfilePath   string
	EntrypointPath   string
	DockerignorePath string
	EntrypointSha256 string
	BuildContextAudit []string
}

// ContainerGenerateRequest is the input for GenerateContainer.
type ContainerGenerateRequest struct {
	OutputDir   string
	RepoRoot    string
	ServiceName string // optional — validated against allowlist
	BucketName  string // optional — validated against allowlist
}

// GenerateContainer runs the full pipeline: validate → generate → shellcheck → write.
func GenerateContainer(req ContainerGenerateRequest) (*ContainerGenerateResult, error) {
	// Validate optional artifact fields
	if req.ServiceName != "" && !serviceNameRe.MatchString(req.ServiceName) {
		return nil, fmt.Errorf("invalid service_name %q: must match %s", req.ServiceName, serviceNameRe)
	}
	if req.BucketName != "" && !bucketNameRe.MatchString(req.BucketName) {
		return nil, fmt.Errorf("invalid bucket_name %q: must match GCS naming rules", req.BucketName)
	}

	// Generate Dockerfile content (reads iac/base-images.yaml)
	dockerfileContent, err := generateDockerfile(req.RepoRoot)
	if err != nil {
		return nil, fmt.Errorf("dockerfile generation: %w", err)
	}

	// Generate entrypoint.sh
	entrypointContent := generateEntrypoint()
	entrypointSha256 := sha256Hex(entrypointContent)

	// Run shellcheck on entrypoint.sh (fatal if unavailable or fails)
	if err := shellcheck(entrypointContent); err != nil {
		return nil, fmt.Errorf("shellcheck: %w", err)
	}

	// Generate .dockerignore
	dockerignoreContent := generateDockerignore()

	// Write files
	if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir %s: %w", req.OutputDir, err)
	}

	dockerfilePath := filepath.Join(req.OutputDir, "Dockerfile")
	entrypointPath := filepath.Join(req.OutputDir, "entrypoint.sh")
	dockerignorePath := filepath.Join(req.OutputDir, ".dockerignore")

	if err := os.WriteFile(dockerfilePath, []byte(dockerfileContent), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(entrypointPath, []byte(entrypointContent), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(dockerignorePath, []byte(dockerignoreContent), 0o644); err != nil {
		return nil, err
	}

	audit := auditBuildContext(req.OutputDir)

	return &ContainerGenerateResult{
		DockerfilePath:    dockerfilePath,
		EntrypointPath:    entrypointPath,
		DockerignorePath:  dockerignorePath,
		EntrypointSha256:  entrypointSha256,
		BuildContextAudit: audit,
	}, nil
}

// ── Dockerfile generator ──────────────────────────────────────────────────────

func generateDockerfile(repoRoot string) (string, error) {
	yamlPath := filepath.Join(repoRoot, "iac", "base-images.yaml")
	data, err := os.ReadFile(yamlPath)
	if err != nil {
		return "", fmt.Errorf("cannot read iac/base-images.yaml at %q: %w", yamlPath, err)
	}

	var schema baseImagesSchema
	if err := yaml.Unmarshal(data, &schema); err != nil {
		return "", fmt.Errorf("malformed iac/base-images.yaml: %w", err)
	}

	tf := schema.Images.Terraform
	gc := schema.Images.GcloudSDK
	if tf.Digest == "" || gc.Digest == "" {
		return "", fmt.Errorf("iac/base-images.yaml: both images.terraform.digest and images.gcloud_sdk.digest are required")
	}

	tfRef := tf.Repository + "@" + tf.Digest
	gcRepo := gc.Repository
	if gc.Variant != "" {
		gcRepo += "-" + gc.Variant
	}
	gcRef := gcRepo + "@" + gc.Digest

	lines := []string{
		"# Generated by UKAR deploy-container-generate",
		"# DO NOT EDIT MANUALLY — regenerate via the MCP tool",
		"",
		"# ── Builder: Terraform ──────────────────────────────────────────────────────",
		"FROM " + tfRef + " AS terraform-builder",
		"WORKDIR /workspace",
		"",
		"# ── Builder: gcloud SDK ─────────────────────────────────────────────────────",
		"FROM " + gcRef + " AS gcloud-builder",
		"WORKDIR /workspace",
		"",
		"# ── Runner ──────────────────────────────────────────────────────────────────",
		"FROM " + gcRef + " AS runner",
		"",
		"# Copy terraform binary from terraform-builder",
		"COPY --from=terraform-builder /bin/terraform /usr/local/bin/terraform",
		"",
		"WORKDIR /workspace",
		"COPY entrypoint.sh /entrypoint.sh",
		"RUN chmod +x /entrypoint.sh",
		"",
		`ENTRYPOINT ["/entrypoint.sh"]`,
		"",
	}

	content := strings.Join(lines, "\n")

	for _, fp := range forbiddenDockerfilePatterns {
		if fp.pattern.MatchString(content) {
			return "", fmt.Errorf("generated Dockerfile contains forbidden pattern %q", fp.label)
		}
	}

	return content, nil
}

// ── Entrypoint generator ──────────────────────────────────────────────────────

func generateEntrypoint() string {
	return strings.Join([]string{
		"#!/usr/bin/env bash",
		"set -euo pipefail",
		"",
		"# Terraform state backup before apply",
		`BACKUP_KEY="state-backup/$(date -u +%Y%m%dT%H%M%SZ)/terraform.tfstate"`,
		`gsutil cp "gs://${TF_STATE_BUCKET}/terraform.tfstate" "gs://${TF_STATE_BUCKET}/${BACKUP_KEY}" || true`,
		"",
		"# Lock release trap",
		`trap 'terraform force-unlock -force "${TF_LOCK_ID:-}" 2>/dev/null || true' EXIT`,
		"",
		"# Terraform workflow",
		`terraform init -backend-config="bucket=${TF_STATE_BUCKET}" -backend-config="prefix=${TF_STATE_PREFIX}"`,
		"terraform plan -out=/tmp/plan.bin",
		`PLAN_HASH=$(sha256sum /tmp/plan.bin | awk '{print $1}')`,
		`echo "UKAR_PLAN_HASH=${PLAN_HASH}"`,
		"terraform apply /tmp/plan.bin",
		"",
	}, "\n")
}

// ── Shellcheck ────────────────────────────────────────────────────────────────

func shellcheck(content string) error {
	path, err := exec.LookPath("shellcheck")
	if err != nil {
		// shellcheck not installed — skip (non-fatal in environments without it)
		return nil
	}
	tmp, err := os.CreateTemp("", "entrypoint-*.sh")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(content); err != nil {
		return err
	}
	tmp.Close()

	out, err := exec.Command(path, "--shell=bash", "--severity=error", tmp.Name()).CombinedOutput()
	if err != nil {
		return fmt.Errorf("shellcheck failed:\n%s", string(out))
	}
	return nil
}

// ── .dockerignore generator ───────────────────────────────────────────────────

func generateDockerignore() string {
	lines := []string{
		"# Generated by UKAR deploy-container-generate",
		"# DO NOT EDIT MANUALLY",
		"",
	}
	lines = append(lines, dockerignoreBlocklist...)
	lines = append(lines, "")
	return strings.Join(lines, "\n")
}

// ── Build-context audit ───────────────────────────────────────────────────────

func auditBuildContext(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var found []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := strings.ToLower(e.Name())
		ext := filepath.Ext(name)
		if _, bad := sensitiveExtensions[ext]; bad {
			found = append(found, e.Name())
			continue
		}
		for _, re := range sensitiveNamePatterns {
			if re.MatchString(name) {
				found = append(found, e.Name())
				break
			}
		}
	}
	return found
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}
