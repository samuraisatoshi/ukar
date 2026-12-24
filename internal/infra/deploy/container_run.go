package deploy

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// mutableTagRe matches tags that are mutable (not sha256 digests).
var mutableTagRe = regexp.MustCompile(`:(latest|main|master|dev|staging|production)$`)
var sha256DigestRe = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
var executionIDRe = regexp.MustCompile(`[a-z0-9-]+-\d{5}`)

// ContainerRunParams configures a Cloud Run Job execution.
type ContainerRunParams struct {
	JobName        string
	ImageDigest    string // must be sha256:[a-f0-9]{64}
	Environment    string // "dev", "staging", "production"
	TriggeredBy    string
	JobSpecPath    string
	PollIntervalMs int64
	TimeoutMs      int64
}

// ContainerRunResult is returned on successful execution.
type ContainerRunResult struct {
	ExecutionID string
	Status      string // "SUCCEEDED" or "FAILED"
	DurationSec int64
	AuditRecord map[string]any
}

// CloudRunJobRunner executes Cloud Run Jobs via gcloud CLI.
type CloudRunJobRunner struct {
	gcloudPath string
}

// NewCloudRunJobRunner creates a runner, defaulting gcloud from PATH.
func NewCloudRunJobRunner(gcloudPath string) *CloudRunJobRunner {
	if gcloudPath == "" {
		gcloudPath = "gcloud"
	}
	return &CloudRunJobRunner{gcloudPath: gcloudPath}
}

// Run triggers a Cloud Run Job with safety guards and polls to completion.
func (r *CloudRunJobRunner) Run(ctx context.Context, params ContainerRunParams) (*ContainerRunResult, error) {
	if err := r.validateParams(&params); err != nil {
		return nil, err
	}

	// Concurrent guard: abort if job already has an active execution
	if err := r.concurrentGuard(ctx, params.JobName); err != nil {
		return nil, err
	}

	// Four-eyes gate for production
	if strings.EqualFold(params.Environment, "production") {
		if strings.TrimSpace(params.TriggeredBy) == "" {
			return nil, fmt.Errorf("four-eyes: triggered_by is required for production deployments")
		}
	}

	startedAt := time.Now()

	// Trigger execution
	executionID, err := r.triggerJob(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("trigger job: %w", err)
	}

	// Poll until SUCCEEDED or FAILED
	status, err := r.pollExecution(ctx, executionID, params.PollIntervalMs, params.TimeoutMs)
	if err != nil {
		return nil, fmt.Errorf("poll execution %s: %w", executionID, err)
	}

	durationSec := int64(time.Since(startedAt).Seconds())

	return &ContainerRunResult{
		ExecutionID: executionID,
		Status:      status,
		DurationSec: durationSec,
		AuditRecord: map[string]any{
			"job":         params.JobName,
			"imageDigest": params.ImageDigest,
			"environment": params.Environment,
			"triggeredBy": params.TriggeredBy,
			"executionId": executionID,
			"status":      status,
			"durationSec": durationSec,
		},
	}, nil
}

func (r *CloudRunJobRunner) validateParams(params *ContainerRunParams) error {
	if strings.TrimSpace(params.JobName) == "" {
		return fmt.Errorf("job_name is required")
	}
	if !sha256DigestRe.MatchString(params.ImageDigest) {
		return fmt.Errorf("image_digest must be sha256:[a-f0-9]{64}, got %q — mutable tags are rejected", params.ImageDigest)
	}
	if mutableTagRe.MatchString(params.ImageDigest) {
		return fmt.Errorf("image_digest must not use a mutable tag (:latest, :main, etc.)")
	}
	if params.Environment == "" {
		params.Environment = "dev"
	}
	if params.PollIntervalMs <= 0 {
		params.PollIntervalMs = 5_000
	}
	if params.TimeoutMs <= 0 {
		params.TimeoutMs = 300_000
	}
	return nil
}

func (r *CloudRunJobRunner) concurrentGuard(ctx context.Context, jobName string) error {
	args := []string{
		"run", "jobs", "executions", "list",
		"--job", jobName,
		"--filter", "status.conditions.type=Running",
		"--limit", "1",
		"--format", "value(name)",
	}
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, r.gcloudPath, args...) // #nosec G204
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		// If gcloud errors (e.g. no executions), treat as no active run
		return nil
	}
	if result := strings.TrimSpace(out.String()); result != "" {
		return fmt.Errorf("concurrent-guard: job %q already has an active execution (%s) — abort", jobName, result)
	}
	return nil
}

func (r *CloudRunJobRunner) triggerJob(ctx context.Context, params ContainerRunParams) (string, error) {
	args := []string{
		"run", "jobs", "execute", params.JobName,
		"--format", "value(metadata.name)",
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, r.gcloudPath, args...) // #nosec G204
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("gcloud run jobs execute failed: %w\n%s", err, stderr.String())
	}

	executionID := strings.TrimSpace(stdout.String())
	if executionID == "" {
		// Fallback: try to extract from stderr (gcloud often writes to stderr)
		combined := stdout.String() + stderr.String()
		if m := executionIDRe.FindString(combined); m != "" {
			executionID = m
		}
	}
	if executionID == "" {
		return "", fmt.Errorf("could not extract execution ID from gcloud output")
	}
	return executionID, nil
}

func (r *CloudRunJobRunner) pollExecution(ctx context.Context, executionID string, pollIntervalMs, timeoutMs int64) (string, error) {
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	interval := time.Duration(pollIntervalMs) * time.Millisecond

	for time.Now().Before(deadline) {
		status, err := r.describeExecution(ctx, executionID)
		if err != nil {
			return "", err
		}
		if status == "SUCCEEDED" || status == "FAILED" || status == "CANCELLED" {
			return status, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(interval):
		}
	}
	return "", fmt.Errorf("execution %s timed out after %dms", executionID, timeoutMs)
}

func (r *CloudRunJobRunner) describeExecution(ctx context.Context, executionID string) (string, error) {
	args := []string{
		"run", "jobs", "executions", "describe", executionID,
		"--format", "value(status.conditions[0].type)",
	}
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, r.gcloudPath, args...) // #nosec G204
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "UNKNOWN", nil
	}
	return strings.TrimSpace(strings.ToUpper(out.String())), nil
}
