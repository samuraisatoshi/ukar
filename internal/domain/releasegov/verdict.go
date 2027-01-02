package releasegov

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// VerdictStatus is the deterministic result of a release preflight check.
type VerdictStatus string

const (
	VerdictPass    VerdictStatus = "PASS"
	VerdictBlocked VerdictStatus = "BLOCKED"
)

// PreflightReceipt records a deterministic preflight evaluation for one commit SHA.
type PreflightReceipt struct {
	Verdict           VerdictStatus `json:"verdict"`
	WorkspaceID       string        `json:"workspace_id"`
	Branch            string        `json:"branch"`
	HeadSHA           string        `json:"head_sha"`
	BaseRef           string        `json:"base_ref,omitempty"`
	PolicySource      string        `json:"policy_source"`
	PolicyHash        string        `json:"policy_hash"`
	Visibility        Visibility    `json:"visibility"`
	CleanTree         bool          `json:"clean_tree"`
	SecSurfaceVerdict string        `json:"secsurface_verdict"`
	SecSurfaceRef     string        `json:"secsurface_ref,omitempty"`
	StackVerifyStatus string        `json:"stack_verify_status"`
	StackCeilingSHA   string        `json:"stack_ceiling_sha,omitempty"`
	LanderStatus      string        `json:"lander_status,omitempty"`
	LanderID          string        `json:"lander_id,omitempty"`
	CommitCount       int           `json:"commit_count"`
	Findings          []Finding     `json:"findings,omitempty"`
	CheckedAt         time.Time     `json:"checked_at"`
	ReceiptHash       string        `json:"receipt_hash"`
}

// PreflightInput aggregates all measured evidence before computing a verdict.
type PreflightInput struct {
	WorkspaceID        string
	Branch             string
	HeadSHA            string
	BaseRef            string
	PolicySource       string
	Policy             Policy
	CleanTree          bool
	ForcePush          bool
	RequireStackVerify bool
	SecSurfaceRan      bool
	SecSurfaceClean    bool
	SecSurfaceCritHigh int
	SecSurfaceRef      string
	SecSurfaceErr      string
	StackRan           bool
	StackAllVerified   bool
	StackCeilingSHA    string
	StackErr           string
	LanderChecked      bool
	LanderVerified     bool
	LanderID           string
	LanderErr          string
	CommitCount        int
	Findings           []Finding
	CheckedAt          time.Time
}

// EvaluatePreflight applies fail-closed release rules and returns a signed-hash receipt.
func EvaluatePreflight(in PreflightInput) PreflightReceipt {
	findings := append([]Finding(nil), in.Findings...)
	if in.Policy.RequireCleanTree && !in.CleanTree {
		findings = append(findings, Finding{
			Check:    "worktree",
			Severity: SeverityHigh,
			Rule:     "dirty_worktree",
			Message:  "working tree has uncommitted changes",
		})
	}
	if in.ForcePush && !in.Policy.AllowForcePush {
		findings = append(findings, Finding{
			Check:    "git_push",
			Severity: SeverityCritical,
			Rule:     "force_push_denied",
			Message:  "force push is forbidden by release policy",
		})
	}

	secVerdict := "skipped"
	if in.Policy.RequireSecSurface {
		switch {
		case in.SecSurfaceErr != "":
			secVerdict = "error"
			findings = append(findings, Finding{
				Check:    "secsurface",
				Severity: SeverityCritical,
				Rule:     "secsurface_unavailable",
				Message:  in.SecSurfaceErr,
			})
		case !in.SecSurfaceRan:
			secVerdict = "missing"
			findings = append(findings, Finding{
				Check:    "secsurface",
				Severity: SeverityCritical,
				Rule:     "secsurface_missing",
				Message:  "security surface check did not run",
			})
		case in.SecSurfaceCritHigh > 0:
			secVerdict = "fail"
			findings = append(findings, Finding{
				Check:    "secsurface",
				Severity: SeverityCritical,
				Rule:     "secsurface_blocking_failures",
				Message:  "security surface check reported critical or high failures",
			})
		default:
			secVerdict = "pass"
		}
	}

	stackStatus := "skipped"
	if in.RequireStackVerify {
		switch {
		case in.StackErr != "":
			stackStatus = "error"
			findings = append(findings, Finding{
				Check:    "stack_verify",
				Severity: SeverityHigh,
				Rule:     "stack_verify_error",
				Message:  in.StackErr,
			})
		case !in.StackRan:
			stackStatus = "missing"
			findings = append(findings, Finding{
				Check:    "stack_verify",
				Severity: SeverityHigh,
				Rule:     "stack_verify_missing",
				Message:  "stack verification is required but did not run",
			})
		case !in.StackAllVerified:
			stackStatus = "unverified"
			findings = append(findings, Finding{
				Check:    "stack_verify",
				Severity: SeverityHigh,
				Rule:     "stack_unverified",
				Message:  "one or more commits lack an independent Author!=Judge PASS verdict",
			})
		default:
			stackStatus = "pass"
		}
	}

	landerStatus := "skipped"
	if in.Policy.RequireLander {
		switch {
		case in.LanderErr != "":
			landerStatus = "error"
			findings = append(findings, Finding{
				Check:    "lander",
				Severity: SeverityCritical,
				Rule:     "lander_unavailable",
				Message:  in.LanderErr,
			})
		case !in.LanderVerified:
			landerStatus = "fail"
			findings = append(findings, Finding{
				Check:    "lander",
				Severity: SeverityCritical,
				Rule:     "lander_required",
				Message:  "target branch has no verifying or landed Lander record",
			})
		default:
			landerStatus = "pass"
		}
	}

	verdict := VerdictPass
	for _, f := range findings {
		if f.Severity == SeverityCritical || f.Severity == SeverityHigh {
			verdict = VerdictBlocked
			break
		}
	}

	policyHash := in.Policy.Hash()
	sum := sha256.Sum256([]byte(in.WorkspaceID + "|" + in.HeadSHA + "|" + policyHash + "|" + string(verdict)))
	return PreflightReceipt{
		Verdict:           verdict,
		WorkspaceID:       in.WorkspaceID,
		Branch:            in.Branch,
		HeadSHA:           in.HeadSHA,
		BaseRef:           in.BaseRef,
		PolicySource:      in.PolicySource,
		PolicyHash:        policyHash,
		Visibility:        in.Policy.Visibility,
		CleanTree:         in.CleanTree,
		SecSurfaceVerdict: secVerdict,
		SecSurfaceRef:     in.SecSurfaceRef,
		StackVerifyStatus: stackStatus,
		StackCeilingSHA:   in.StackCeilingSHA,
		LanderStatus:      landerStatus,
		LanderID:          in.LanderID,
		CommitCount:       in.CommitCount,
		Findings:          findings,
		CheckedAt:         in.CheckedAt,
		ReceiptHash:       hex.EncodeToString(sum[:]),
	}
}
