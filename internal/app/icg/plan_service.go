package icgapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// PlanResult is the structured output of icg.plan.
type PlanResult struct {
	ToAdd     int          `json:"to_add"`
	ToChange  int          `json:"to_change"`
	ToDestroy int          `json:"to_destroy"`
	Resources []PlanChange `json:"resources"`
}

// PlanChange describes a single resource action in the plan.
type PlanChange struct {
	Action  string `json:"action"` // create | update | destroy | replace
	Address string `json:"address"`
}

// ErrNoPriorCompile is returned when generated artifacts are missing or stale.
var ErrNoPriorCompile = errors.New("icg: no compiled artifacts found — run icg.codegen-compile first")

// ErrDestroyProtected is returned when a prod plan has destroys without force_destroy.
var ErrDestroyProtected = errors.New("icg: plan includes destroys in env=prod — set force_destroy:true to confirm")

// ErrPlanFailed wraps terraform error output with a human-readable diagnosis.
type ErrPlanFailed struct {
	Reason string
	Output string
}

func (e *ErrPlanFailed) Error() string {
	return "icg: terraform plan failed: " + e.Reason
}

// ErrPlanTimeout is returned when terraform plan exceeds the configured timeout.
type ErrPlanTimeout struct {
	PartialOutput string
}

func (e *ErrPlanTimeout) Error() string {
	return "icg: terraform plan timed out"
}

// PlanCodegen executes terraform plan on the compiled artifacts for env.
// No gate-check required — plan is read-only. Destroys in prod require force_destroy.
func (s *Service) PlanCodegen(ctx context.Context, workspaceID, sessionID, env string, forceDestroy bool, timeoutSec int) (PlanResult, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return PlanResult{}, err
	}
	if env == "" {
		return PlanResult{}, fmt.Errorf("icg: env is required")
	}
	artifactsDir := "generated/terraform/" + workspaceID + "/" + env
	if err := validatePlanArtifacts(artifactsDir); err != nil {
		return PlanResult{}, err
	}
	if timeoutSec <= 0 {
		timeoutSec = 300
	}
	result, err := runTerraformPlan(ctx, artifactsDir, env, timeoutSec)
	if err != nil {
		return PlanResult{}, err
	}
	if result.ToDestroy > 0 && env == "prod" && !forceDestroy {
		return PlanResult{}, ErrDestroyProtected
	}
	_ = s.store.InsertComplianceRun(ctx, icg.ComplianceRun{
		ID:          fmt.Sprintf("plan-%s-%s-%d", workspaceID, env, time.Now().UnixNano()),
		WorkspaceID: workspaceID,
		Env:         env,
		PolicyID:    "icg-plan-evidence",
		Status:      "pass",
		Detail:      fmt.Sprintf("plan: +%d ~%d -%d", result.ToAdd, result.ToChange, result.ToDestroy),
		CreatedAt:   time.Now(),
	})
	if sessionID != "" {
		_ = s.recordCheck(ctx, workspaceID, sessionID, env, "plan")
	}
	return result, nil
}

func validatePlanArtifacts(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		return ErrNoPriorCompile
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tf") {
			return nil
		}
	}
	return ErrNoPriorCompile
}

var (
	rePlanSummary = regexp.MustCompile(`Plan:\s+(\d+) to add,\s+(\d+) to change,\s+(\d+) to destroy`)
	rePlanWillBe  = regexp.MustCompile(`(?m)^\s+#\s+(\S+)\s+will be\s+(\w+)`)
	rePlanReplace = regexp.MustCompile(`(?m)^\s+#\s+(\S+)\s+must be replaced`)
)

func runTerraformPlan(ctx context.Context, dir, env string, timeoutSec int) (PlanResult, error) {
	tctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	cmd := exec.CommandContext(tctx, "terraform", "plan", "-no-color", "-out="+env+".tfplan")
	cmd.Dir = dir
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	runErr := cmd.Run()
	output := buf.String()

	if tctx.Err() == context.DeadlineExceeded {
		return PlanResult{}, &ErrPlanTimeout{PartialOutput: output}
	}
	if runErr != nil {
		return PlanResult{}, &ErrPlanFailed{Reason: diagnoseTerraformError(output), Output: output}
	}
	return parsePlanOutput(output), nil
}

func parsePlanOutput(output string) PlanResult {
	var result PlanResult
	if m := rePlanSummary.FindStringSubmatch(output); m != nil {
		result.ToAdd, _ = strconv.Atoi(m[1])
		result.ToChange, _ = strconv.Atoi(m[2])
		result.ToDestroy, _ = strconv.Atoi(m[3])
	}
	seen := map[string]bool{}
	for _, m := range rePlanWillBe.FindAllStringSubmatch(output, -1) {
		addr := m[1]
		if !seen[addr] {
			seen[addr] = true
			result.Resources = append(result.Resources, PlanChange{Address: addr, Action: m[2]})
		}
	}
	for _, m := range rePlanReplace.FindAllStringSubmatch(output, -1) {
		addr := m[1]
		if !seen[addr] {
			seen[addr] = true
			result.Resources = append(result.Resources, PlanChange{Address: addr, Action: "replace"})
		}
	}
	return result
}

var (
	gcpCredKeywords = []string{"credentials", "google_credentials", "unable to parse credentials", "could not find default credentials"}
	lockKeywords    = []string{"state lock", "error acquiring the state lock"}
	initKeywords    = []string{"required provider", "terraform init", "provider registry"}
)

func diagnoseTerraformError(output string) string {
	low := strings.ToLower(output)
	for _, k := range gcpCredKeywords {
		if strings.Contains(low, k) {
			return "GCP credential error — check GOOGLE_APPLICATION_CREDENTIALS or gcloud auth"
		}
	}
	for _, k := range lockKeywords {
		if strings.Contains(low, k) {
			return "state is locked — run terraform force-unlock or wait for the lock to expire"
		}
	}
	for _, k := range initKeywords {
		if strings.Contains(low, k) {
			return "provider not initialized — run terraform init first"
		}
	}
	return "terraform plan failed — check plan_output for details"
}
