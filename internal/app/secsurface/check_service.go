package secsurfaceapp

// check_service.go — resolve the stack, run the checks and save the report (CD-SECSURF-EVALUATOR).

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

// RefPrefix is the prefix of a report ref; ref_read serves the full report.
const RefPrefix = "ref:secsurf-report:"

// TreeOpener opens the repository of a workspace.
type TreeOpener interface {
	Open(ctx context.Context, workspaceID string) (TreeReader, error)
}

// ReportStore saves and reads the report bytes by key.
type ReportStore interface {
	Save(ctx context.Context, rep secsurface.Report, raw []byte) error
	Get(ctx context.Context, key string) ([]byte, bool, error)
}

// CheckDeps are the ports and the loaded ontology of the check service.
type CheckDeps struct {
	Resolver *StackResolver
	Trees    TreeOpener
	Reports  ReportStore
	Policies PolicyReader
	Scans    ScanStore
	Entities EntityLister
	Rules    secsurface.RuleSet
	TBox     icg.TBox
	Packs    secsurface.PackSet
	Edges    EdgeLister
	Auth     AuthModeReader
	Code     CodeGraphReader
	Coverage CallCoverageReader
	// ParseEdgeAuth parses the edge auth file of the policy commit (CD-SECSURF-EDGE-AUTH).
	ParseEdgeAuth EdgeAuthParser
}

// CheckService runs the security surface check of a workspace commit.
type CheckService struct{ d CheckDeps }

// NewCheckService refuses a service with a missing port.
func NewCheckService(d CheckDeps) (*CheckService, error) {
	if d.Resolver == nil || d.Trees == nil || d.Reports == nil || d.Policies == nil || d.Scans == nil || d.Entities == nil {
		return nil, fmt.Errorf("secsurface check: a port is nil")
	}
	if len(d.Packs.Packs) == 0 {
		return nil, fmt.Errorf("%w: secsurface check: no packs are loaded", secsurface.ErrPackInvalid)
	}
	return &CheckService{d: d}, nil
}

// CheckOutput is the short answer: the summary, the failing and open checks, the findings and a ref.
type CheckOutput struct {
	Key           string               `json:"key"`
	Ref           string               `json:"ref"`
	Workspace     string               `json:"workspace"`
	Commit        string               `json:"commit"`
	Summary       secsurface.Summary   `json:"summary"`
	Failing       []string             `json:"failing"`
	NeedsEvidence []string             `json:"needs_evidence"`
	Findings      []secsurface.Finding `json:"findings"`
}

// Check evaluates the workspace at rev and saves the report.
func (s *CheckService) Check(ctx context.Context, workspaceID, rev string) (CheckOutput, error) {
	rep, err := s.RunReport(ctx, workspaceID, rev, "")
	if err != nil {
		return CheckOutput{}, err
	}
	return outputOf(rep), nil
}

// RunReport runs the check of a workspace commit, saves the report and gives it whole. The PR gate uses it.
// policyRev names the commit of the edge auth file; empty means rev. The PR gate passes the target commit.
func (s *CheckService) RunReport(ctx context.Context, workspaceID, rev, policyRev string) (secsurface.Report, error) {
	if workspaceID == "" {
		return secsurface.Report{}, fmt.Errorf("secsurface check: workspace_id is required")
	}
	tree, err := s.d.Trees.Open(ctx, workspaceID)
	if err != nil {
		return secsurface.Report{}, fmt.Errorf("secsurface check: workspace %s: open repository: %w", workspaceID, err)
	}
	res, err := s.d.Resolver.Resolve(ctx, workspaceID, tree, rev)
	if err != nil {
		return secsurface.Report{}, err
	}
	listing, err := tree.ListFiles(ctx, res.Commit)
	if err != nil {
		return secsurface.Report{}, fmt.Errorf("secsurface check: workspace %s: %w", workspaceID, err)
	}
	edge, err := s.edgeAuth(ctx, tree, res.Commit, listing, policyRev)
	if err != nil {
		return secsurface.Report{}, fmt.Errorf("secsurface check: workspace %s: %w", workspaceID, err)
	}
	detectors := NewDetectors(DetectorDeps{Tree: tree, Listing: listing, Policies: s.d.Policies, Scans: s.d.Scans,
		Entities: s.d.Entities, Rules: s.d.Rules, TBox: s.d.TBox,
		Edges: s.d.Edges, Auth: s.d.Auth, Code: s.d.Code, Coverage: s.d.Coverage, EdgeAuth: edge})
	rep, err := secsurface.Run(ctx, secsurface.Target{Workspace: workspaceID, Commit: res.Commit}, s.d.Rules, res, s.d.Packs.Packs, detectors)
	if err != nil {
		return secsurface.Report{}, fmt.Errorf("secsurface check: workspace %s: %w", workspaceID, err)
	}
	raw, err := json.Marshal(rep)
	if err != nil {
		return secsurface.Report{}, fmt.Errorf("secsurface check: marshal report %s: %w", rep.Key, err)
	}
	if err := s.d.Reports.Save(ctx, rep, raw); err != nil {
		return secsurface.Report{}, err
	}
	return rep, nil
}

// Report gives the stored report bytes of a key.
func (s *CheckService) Report(ctx context.Context, key string) ([]byte, error) {
	raw, found, err := s.d.Reports.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("secsurface check: no report with key %q", key)
	}
	return raw, nil
}

func outputOf(rep secsurface.Report) CheckOutput {
	out := CheckOutput{Key: rep.Key, Ref: RefPrefix + rep.Key, Workspace: rep.Workspace, Commit: rep.Commit,
		Summary: rep.Summary, Failing: []string{}, NeedsEvidence: []string{}, Findings: rep.Findings}
	for _, r := range rep.Results {
		switch r.Verdict {
		case secsurface.VerdictFail:
			out.Failing = append(out.Failing, string(r.Severity)+" "+r.CheckID)
		case secsurface.VerdictNeedsEvidence:
			out.NeedsEvidence = append(out.NeedsEvidence, string(r.Severity)+" "+r.CheckID)
		}
	}
	return out
}

// edgeAuth loads the edge auth file of the policy commit. A file error goes to the code detector, so only it fails.
func (s *CheckService) edgeAuth(ctx context.Context, tree TreeReader, commit string, listing secsurface.TreeListing, policyRev string) (edgeAuthInput, error) {
	if policyRev == "" || policyRev == commit {
		return loadEdgeAuth(ctx, tree, listing, commit, s.d.ParseEdgeAuth), nil
	}
	pc, err := tree.ResolveCommit(ctx, policyRev)
	if err != nil {
		return edgeAuthInput{}, fmt.Errorf("policy commit %s: %w", policyRev, err)
	}
	pl, err := tree.ListFiles(ctx, pc)
	if err != nil {
		return edgeAuthInput{}, fmt.Errorf("policy commit %s: %w", pc, err)
	}
	return loadEdgeAuth(ctx, tree, pl, pc, s.d.ParseEdgeAuth), nil
}
