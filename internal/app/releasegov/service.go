package releasegovapp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/releasegov"
)

// Deps supplies the ports used by Service.
type Deps struct {
	Inspector  RepoInspector
	Parser     PolicyParser
	SecSurface SecSurfaceChecker
	Stack      StackVerifier
	Lander     LanderVerifier
	Receipts   ReceiptStore
	Pusher     GitPusher
	GitHub     GitHubClient
	Now        func() time.Time
}

// Service runs deterministic release preflight and policy checks.
type Service struct {
	d Deps
}

// NewService constructs a Service and requires Inspector and Parser.
func NewService(d Deps) (*Service, error) {
	if d.Inspector == nil || d.Parser == nil {
		return nil, fmt.Errorf("releasegov: inspector and parser are required")
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d}, nil
}

// PreflightRequest identifies the target workspace and commit range to evaluate.
type PreflightRequest struct {
	WorkspaceID        string
	Branch             string
	BaseRef            string
	HeadRef            string
	ForcePush          bool
	RequireStackVerify *bool
}

// PolicyCheckResult summarizes policy loading and validation for a workspace.
type PolicyCheckResult struct {
	WorkspaceID string            `json:"workspace_id"`
	Source      string            `json:"source"`
	PolicyHash  string            `json:"policy_hash"`
	Valid       bool              `json:"valid"`
	Policy      releasegov.Policy `json:"policy"`
	Error       string            `json:"error,omitempty"`
}

// Preflight runs deterministic leak, branch, secsurface, and stack checks.
func (s *Service) Preflight(ctx context.Context, req PreflightRequest) (releasegov.PreflightReceipt, error) {
	if strings.TrimSpace(req.WorkspaceID) == "" {
		return releasegov.PreflightReceipt{}, fmt.Errorf("releasegov: workspace_id is required")
	}
	root, err := s.d.Inspector.ResolveWorkspaceRoot(ctx, req.WorkspaceID)
	if err != nil {
		return releasegov.PreflightReceipt{}, err
	}
	policy, source, err := s.loadPolicy(ctx, root)
	if err != nil {
		return releasegov.PreflightReceipt{}, err
	}
	headRef := strings.TrimSpace(req.HeadRef)
	if headRef == "" {
		headRef = "HEAD"
	}
	if !releasegov.IsValidBranchName(headRef) {
		return releasegov.PreflightReceipt{}, fmt.Errorf("releasegov: invalid head_ref %q", headRef)
	}
	baseRef := strings.TrimSpace(req.BaseRef)
	if baseRef != "" && !releasegov.IsValidBranchName(baseRef) {
		return releasegov.PreflightReceipt{}, fmt.Errorf("releasegov: invalid base_ref %q", baseRef)
	}

	insp, err := s.d.Inspector.Inspect(ctx, root, baseRef, headRef)
	if err != nil {
		return releasegov.PreflightReceipt{}, err
	}
	branch := strings.TrimSpace(req.Branch)
	if branch == "" {
		branch = insp.Branch
	}

	var findings []releasegov.Finding
	findings = append(findings, releasegov.CheckForbiddenPaths(insp.TrackedPaths, policy)...)
	findings = append(findings, releasegov.CheckReleaseBranchWindow(insp.ActiveReleaseBranches, policy.ReleaseBranchWindow)...)
	for _, c := range insp.Commits {
		findings = append(findings, releasegov.ScanUnifiedDiff(c.SHA, c.Diff, policy)...)
	}

	requireStack := policy.RequireStackVerify
	if req.RequireStackVerify != nil {
		requireStack = *req.RequireStackVerify
	}

	in := releasegov.PreflightInput{
		WorkspaceID:        req.WorkspaceID,
		Branch:             branch,
		HeadSHA:            insp.HeadSHA,
		BaseRef:            baseRef,
		PolicySource:       source,
		Policy:             policy,
		CleanTree:          insp.CleanTree,
		ForcePush:          req.ForcePush,
		RequireStackVerify: requireStack,
		CommitCount:        len(insp.Commits),
		Findings:           findings,
		CheckedAt:          s.d.Now().UTC(),
	}

	if policy.RequireSecSurface {
		if s.d.SecSurface == nil {
			in.SecSurfaceErr = "security surface checker is unavailable"
		} else {
			sum, secErr := s.d.SecSurface.CheckCommit(ctx, req.WorkspaceID, insp.HeadSHA)
			if secErr != nil {
				in.SecSurfaceErr = secErr.Error()
			} else {
				in.SecSurfaceRan = true
				in.SecSurfaceClean = sum.Clean
				if len(sum.Failing) > 0 {
					in.SecSurfaceCritHigh = policy.CountBlockingSecSurfaceFails(sum.Failing)
				} else {
					in.SecSurfaceCritHigh = sum.CriticalOrHighFail
				}
				in.SecSurfaceRef = sum.Ref
			}
		}
	}

	if requireStack {
		switch {
		case baseRef == "":
			in.StackErr = "base_ref is required when stack verification is enabled"
		case s.d.Stack == nil:
			in.StackErr = "stack verifier is unavailable"
		default:
			sum, stErr := s.d.Stack.Verify(ctx, req.WorkspaceID, root, baseRef, insp.HeadSHA)
			if stErr != nil {
				in.StackErr = stErr.Error()
			} else {
				in.StackRan = true
				in.StackAllVerified = sum.AllVerified
				in.StackCeilingSHA = sum.CeilingSHA
			}
		}
	}

	if policy.RequireLander {
		if s.d.Lander == nil {
			in.LanderErr = "lander verifier is unavailable"
		} else {
			sum, lErr := s.d.Lander.CheckBranchLanding(ctx, req.WorkspaceID, branch)
			if lErr != nil {
				in.LanderErr = lErr.Error()
			} else {
				in.LanderChecked = true
				in.LanderVerified = sum.Verified
				in.LanderID = sum.LanderID
			}
		}
	}

	receipt := releasegov.EvaluatePreflight(in)
	if receipt.Verdict == releasegov.VerdictPass && s.d.Receipts != nil {
		s.d.Receipts.Save(receipt)
	}
	return receipt, nil
}

// PolicyCheck loads and validates .ukar/release-policy.yaml or reports the default policy.
func (s *Service) PolicyCheck(ctx context.Context, workspaceID string) (PolicyCheckResult, error) {
	if strings.TrimSpace(workspaceID) == "" {
		return PolicyCheckResult{}, fmt.Errorf("releasegov: workspace_id is required")
	}
	root, err := s.d.Inspector.ResolveWorkspaceRoot(ctx, workspaceID)
	if err != nil {
		return PolicyCheckResult{}, err
	}
	raw, found, err := s.d.Inspector.ReadPolicyFile(ctx, root)
	if err != nil {
		return PolicyCheckResult{}, err
	}
	if !found {
		def := releasegov.DefaultPolicy()
		return PolicyCheckResult{
			WorkspaceID: workspaceID,
			Source:      "default",
			PolicyHash:  def.Hash(),
			Valid:       true,
			Policy:      def,
		}, nil
	}
	p, err := s.d.Parser.ParsePolicy(raw)
	if err != nil {
		return PolicyCheckResult{
			WorkspaceID: workspaceID,
			Source:      ".ukar/release-policy.yaml",
			Valid:       false,
			Error:       err.Error(),
		}, nil
	}
	return PolicyCheckResult{
		WorkspaceID: workspaceID,
		Source:      ".ukar/release-policy.yaml",
		PolicyHash:  p.Hash(),
		Valid:       true,
		Policy:      p,
	}, nil
}

func (s *Service) loadPolicy(ctx context.Context, root string) (releasegov.Policy, string, error) {
	raw, found, err := s.d.Inspector.ReadPolicyFile(ctx, root)
	if err != nil {
		return releasegov.Policy{}, "", err
	}
	if !found {
		return releasegov.DefaultPolicy(), "default", nil
	}
	p, err := s.d.Parser.ParsePolicy(raw)
	if err != nil {
		return releasegov.Policy{}, "", err
	}
	return p, ".ukar/release-policy.yaml", nil
}
