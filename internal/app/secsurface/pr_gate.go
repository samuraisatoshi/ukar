package secsurfaceapp

// pr_gate.go — the security surface gate of PR create and merge (CD-SECSURF-FIREBASE-PR-GATE).
// Check the source commit; read the baseline and waivers from the target commit. Every failure to decide refuses, with its cause.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/adopr"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

// ReportRunner runs the check of a commit and gives the saved report.
type ReportRunner interface {
	RunReport(ctx context.Context, workspaceID, rev, policyRev string) (secsurface.Report, error)
}

// GateDeps are the inputs of the PR gate. The parse funcs read the files of the target tree strictly.
type GateDeps struct {
	Config        secsurface.GateConfig
	Runner        ReportRunner
	Trees         TreeOpener
	BaselinePath  string
	WaiversPath   string
	ParseBaseline func([]byte) (secsurface.Baseline, error)
	ParseWaivers  func([]byte) (secsurface.Waivers, error)
	Now           func() time.Time
}

// PRGate implements the adopr security gate ports.
type PRGate struct{ d GateDeps }

// NewPRGate builds the gate. Every dependency is required.
func NewPRGate(d GateDeps) (*PRGate, error) {
	if d.Runner == nil || d.Trees == nil || d.ParseBaseline == nil || d.ParseWaivers == nil || d.Now == nil ||
		d.BaselinePath == "" || d.WaiversPath == "" {
		return nil, errors.New("secsurface: the PR gate needs a runner, a tree opener, the file paths, the parsers and a clock")
	}
	if err := d.Config.Validate(); err != nil {
		return nil, err
	}
	return &PRGate{d: d}, nil
}

// CoversRepo is true when the config lists the repository.
func (g *PRGate) CoversRepo(projectID, repoID string) bool {
	_, ok := g.d.Config.Repo(projectID, repoID)
	return ok
}

// Covers is true when the target branch is protected for the repository.
func (g *PRGate) Covers(projectID, repoID, targetBranch string) bool {
	r, ok := g.d.Config.Repo(projectID, repoID)
	return ok && r.Protects(targetBranch)
}

// Check refuses the PR when the decision blocks it, or when the gate cannot decide.
func (g *PRGate) Check(ctx context.Context, req adopr.GateRequest) error {
	r, ok := g.d.Config.Repo(req.ProjectID, req.RepositoryID)
	if !ok || !r.Protects(req.TargetBranch) {
		return nil
	}
	if req.SourceCommit == "" || req.TargetCommit == "" {
		return fmt.Errorf("%w: PR %s/%s into %s has no source or target commit, so the gate cannot decide", adopr.ErrSecurityGate, req.ProjectID, req.RepositoryID, req.TargetBranch)
	}
	rep, err := g.d.Runner.RunReport(ctx, r.Workspace, req.SourceCommit, req.TargetCommit)
	if err != nil {
		return fmt.Errorf("%w: check of source commit %s in workspace %s: %v. If the commit is not local, run git fetch in the workspace repository",
			adopr.ErrSecurityGate, req.SourceCommit, r.Workspace, err)
	}
	b, w, err := g.targetFiles(ctx, r.Workspace, req.TargetBranch, req.TargetCommit)
	if err != nil {
		return fmt.Errorf("%w: %v", adopr.ErrSecurityGate, err)
	}
	d := secsurface.Decide(rep, b, w, g.d.Now())
	if !d.Allowed {
		return fmt.Errorf("%w: %s\nReport: %s%s", adopr.ErrSecurityGate, d.Message(), RefPrefix, rep.Key)
	}
	return nil
}

// targetFiles reads the baseline (required) and the waivers (optional) of the target commit.
func (g *PRGate) targetFiles(ctx context.Context, ws, branch, commit string) (secsurface.Baseline, secsurface.Waivers, error) {
	none := secsurface.Waivers{Version: secsurface.GateFileVersion}
	tree, err := g.d.Trees.Open(ctx, ws)
	if err != nil {
		return secsurface.Baseline{}, none, fmt.Errorf("workspace %s: open repository: %w", ws, err)
	}
	full, err := tree.ResolveCommit(ctx, commit)
	if err != nil {
		return secsurface.Baseline{}, none, fmt.Errorf("target %s commit %s: %w. Run git fetch in the workspace repository", branch, commit, err)
	}
	listing, err := tree.ListFiles(ctx, full)
	if err != nil {
		return secsurface.Baseline{}, none, fmt.Errorf("target %s commit %s: %w", branch, full, err)
	}
	var baseFile, waiverFile *secsurface.TreeFile
	for i, f := range listing.Files {
		switch f.Path {
		case g.d.BaselinePath:
			baseFile = &listing.Files[i]
		case g.d.WaiversPath:
			waiverFile = &listing.Files[i]
		}
	}
	if baseFile == nil {
		return secsurface.Baseline{}, none, fmt.Errorf("target %s commit %s has no %s: generate the baseline before the gate is on", branch, full, g.d.BaselinePath)
	}
	raw, err := tree.ReadFile(ctx, *baseFile)
	if err != nil {
		return secsurface.Baseline{}, none, fmt.Errorf("target %s: read %s: %w", branch, g.d.BaselinePath, err)
	}
	b, err := g.d.ParseBaseline(raw)
	if err != nil {
		return secsurface.Baseline{}, none, fmt.Errorf("target %s: %w", branch, err)
	}
	if waiverFile == nil {
		return b, none, nil
	}
	if raw, err = tree.ReadFile(ctx, *waiverFile); err != nil {
		return secsurface.Baseline{}, none, fmt.Errorf("target %s: read %s: %w", branch, g.d.WaiversPath, err)
	}
	w, err := g.d.ParseWaivers(raw)
	if err != nil {
		return secsurface.Baseline{}, none, fmt.Errorf("target %s: %w", branch, err)
	}
	return b, w, nil
}
