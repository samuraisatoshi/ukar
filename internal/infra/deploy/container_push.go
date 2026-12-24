package deploy

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// ── Sensitive file detection ──────────────────────────────────────────────────

var pushSensitiveExts = map[string]struct{}{
	".pem": {}, ".key": {}, ".p12": {}, ".pfx": {},
}
var pushSensitiveBasenames = map[string]struct{}{
	".env": {},
}
var pushSensitiveNameRe = regexp.MustCompile(`(?i)credentials`)
var digestRe = regexp.MustCompile(`sha256:[a-f0-9]{64}`)

// ── DTOs ──────────────────────────────────────────────────────────────────────

// ContainerPushParams holds all inputs for a push operation.
type ContainerPushParams struct {
	OutputDir  string
	Tag        string
	Registry   string
	BuilderSA  string // required; fully-qualified SA email
	Preview    bool
}

// ContainerPushResult is returned on a successful real push.
type ContainerPushResult struct {
	ImageDigest string
}

// ContainerPushPreviewResult is returned in preview mode.
type ContainerPushPreviewResult struct {
	Tag          string   `json:"tag"`
	Registry     string   `json:"registry"`
	FileCount    int      `json:"file_count"`
	AuditResult  string   `json:"audit_result"` // "clean" or "blocked"
	BlockedFiles []string `json:"blocked_files"`
}

// ── GcloudPushAdapter ─────────────────────────────────────────────────────────

// GcloudPushAdapter executes `gcloud builds submit` with array args (OWASP A03).
type GcloudPushAdapter struct {
	gcloudPath string
}

// NewGcloudPushAdapter creates a GcloudPushAdapter, resolving gcloud from PATH if empty.
func NewGcloudPushAdapter(gcloudPath string) *GcloudPushAdapter {
	if gcloudPath == "" {
		gcloudPath = "gcloud"
	}
	return &GcloudPushAdapter{gcloudPath: gcloudPath}
}

// Push submits the build context to GCP Cloud Build or returns preview metadata.
func (a *GcloudPushAdapter) Push(ctx context.Context, params ContainerPushParams) (*ContainerPushResult, *ContainerPushPreviewResult, error) {
	if strings.TrimSpace(params.BuilderSA) == "" {
		return nil, nil, fmt.Errorf("builder_sa is required — pass a fully-qualified service account email")
	}

	sensitive := auditSensitiveFiles(params.OutputDir)

	if params.Preview {
		entries, _ := os.ReadDir(params.OutputDir)
		auditResult := "clean"
		if len(sensitive) > 0 {
			auditResult = "blocked"
		}
		return nil, &ContainerPushPreviewResult{
			Tag:          params.Tag,
			Registry:     params.Registry,
			FileCount:    len(entries),
			AuditResult:  auditResult,
			BlockedFiles: sensitive,
		}, nil
	}

	if len(sensitive) > 0 {
		return nil, nil, fmt.Errorf(
			"build context audit failed — sensitive files detected:\n%s\nRemove or .gitignore these files before pushing",
			strings.Join(sensitive, "\n"),
		)
	}

	// Build arg array — no shell string interpolation (OWASP A03)
	args := []string{
		"builds", "submit",
		"--tag", params.Tag,
		"--service-account", params.BuilderSA,
		params.OutputDir,
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, a.gcloudPath, args...) // #nosec G204 — args built via allowlist
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, nil, fmt.Errorf("gcloud builds submit failed: %w\n%s", err, stderr.String())
	}

	combined := stdout.String() + "\n" + stderr.String()
	digest := extractImageDigest(combined)
	if digest == "" {
		return nil, nil, fmt.Errorf("gcloud builds submit succeeded but no sha256 digest found in output")
	}

	return &ContainerPushResult{ImageDigest: digest}, nil, nil
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func auditSensitiveFiles(dir string) []string {
	var found []string
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		name := strings.ToLower(info.Name())
		ext := filepath.Ext(name)
		if _, bad := pushSensitiveExts[ext]; bad {
			found = append(found, path)
			return nil
		}
		if _, bad := pushSensitiveBasenames[name]; bad {
			found = append(found, path)
			return nil
		}
		if pushSensitiveNameRe.MatchString(name) {
			found = append(found, path)
		}
		return nil
	})
	return found
}

func extractImageDigest(output string) string {
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "Digest:") || digestRe.MatchString(line) {
			if m := digestRe.FindString(line); m != "" {
				return m
			}
		}
	}
	return ""
}
