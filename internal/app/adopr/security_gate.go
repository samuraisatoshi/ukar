package adopr

// security_gate.go — the optional security surface gate of Create and Merge (CD-SECSURF-FIREBASE-PR-GATE).
// With no gate, or a repository that the gate does not cover, Create and Merge act as before and make no extra call.

import (
	"context"
	"fmt"

	domain "github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

// SecurityGate judges the head commit of a PR. Covers is cheap and makes no I/O.
// Check gives nil to allow, or an error that wraps domain.ErrSecurityGate.
type SecurityGate interface {
	Covers(projectID, repoID, targetBranch string) bool
	Check(ctx context.Context, req domain.GateRequest) error
}

// CommitReader reads the commits that the gate needs from ADO.
type CommitReader interface {
	BranchHead(ctx context.Context, projectID, repoID, branch string) (string, error)
	PRCommits(ctx context.Context, projectID, repoID string, prID int) (source, target, targetBranch string, err error)
}

// RepoGate is the repository-level view of the gate, so Merge reads the PR only for a covered repository.
type RepoGate interface {
	CoversRepo(projectID, repoID string) bool
}

// WithSecurityGate sets the gate. Both ports are required together.
func (s *PRService) WithSecurityGate(g SecurityGate, commits CommitReader) *PRService {
	if g == nil || commits == nil {
		panic("adopr: WithSecurityGate needs a gate and a commit reader")
	}
	s.gate, s.commits = g, commits
	return s
}

// gateCreate judges the source branch head against the target branch head.
func (s *PRService) gateCreate(ctx context.Context, req domain.CreatePRRequest) error {
	if s.gate == nil || !s.gate.Covers(req.ProjectID, req.RepositoryID, req.TargetBranch) {
		return nil
	}
	source, err := s.commits.BranchHead(ctx, req.ProjectID, req.RepositoryID, req.SourceBranch)
	if err != nil {
		return fmt.Errorf("%w: read the head of %s: %v", domain.ErrSecurityGate, req.SourceBranch, err)
	}
	target, err := s.commits.BranchHead(ctx, req.ProjectID, req.RepositoryID, req.TargetBranch)
	if err != nil {
		return fmt.Errorf("%w: read the head of %s: %v", domain.ErrSecurityGate, req.TargetBranch, err)
	}
	return s.gate.Check(ctx, domain.GateRequest{ProjectID: req.ProjectID, RepositoryID: req.RepositoryID,
		TargetBranch: req.TargetBranch, SourceCommit: source, TargetCommit: target})
}

// gateMerge judges the current source commit of the PR, and pins it in opts so a newer push fails the completion.
func (s *PRService) gateMerge(ctx context.Context, projectID, repoID string, prID int, opts *domain.MergeOptions) error {
	if s.gate == nil {
		return nil
	}
	if rg, ok := s.gate.(RepoGate); ok && !rg.CoversRepo(projectID, repoID) {
		return nil
	}
	source, target, branch, err := s.commits.PRCommits(ctx, projectID, repoID, prID)
	if err != nil {
		return fmt.Errorf("%w: read the commits of PR %d: %v", domain.ErrSecurityGate, prID, err)
	}
	if !s.gate.Covers(projectID, repoID, branch) {
		return nil
	}
	if err := s.gate.Check(ctx, domain.GateRequest{ProjectID: projectID, RepositoryID: repoID,
		TargetBranch: branch, SourceCommit: source, TargetCommit: target}); err != nil {
		return err
	}
	opts.SourceCommit = source
	return nil
}
