package worktree

import (
	"fmt"
	"path/filepath"
	"strings"
)

// DefaultBaseDir is the canonical relative directory (under repoRoot) for
// provisioned worktrees when WORKTREE_BASE_PATH is not set. All callers
// (worktree.manage, cardtask.dispatch, swarm) must resolve to this same
// value so they observe the same set of active worktrees — see ADR-006
// addendum in docs/Decisions.md.
const DefaultBaseDir = ".ukar/worktrees"

// GitWorktreePort abstracts the git worktree CLI operations.
type GitWorktreePort interface {
	// Add creates a new worktree at path on branch. Creates the branch if absent.
	Add(repoRoot, path, branch string) error
	// Remove deletes the worktree at path. Returns nil if not found (idempotent).
	Remove(repoRoot, path string) error
	// List returns all registered worktrees as (path, branch) pairs.
	List(repoRoot string) ([]WorktreeRecord, error)
	// DeleteBranch deletes a local branch. Returns nil if not found.
	DeleteBranch(repoRoot, branch string) error
}

// WorktreeProvisioningService manages isolated git worktrees for swarm workers.
type WorktreeProvisioningService struct {
	repoRoot string
	baseDir  string // usually relative to repoRoot, but may be an absolute override (see baseAbs)
	port     GitWorktreePort
}

// NewWorktreeProvisioningService creates the service.
// baseDir is normally the relative directory under repoRoot (e.g.
// ".ukar/worktrees"), but callers may pass an absolute path (e.g. via a
// WORKTREE_BASE_PATH override) — see baseAbs.
func NewWorktreeProvisioningService(repoRoot, baseDir string, port GitWorktreePort) *WorktreeProvisioningService {

	return &WorktreeProvisioningService{repoRoot: repoRoot, baseDir: baseDir, port: port}
}

// baseAbs resolves the worktree base directory to an absolute path.
// filepath.Join(s.repoRoot, s.baseDir, ...) does not detect that baseDir is
// already absolute — it just concatenates the two, corrupting the path. That
// is exactly what happened when WORKTREE_BASE_PATH was set to an absolute
// override (CD-WORKTREE-ABS-BASEDIR-BUG).
func (s *WorktreeProvisioningService) baseAbs() string {
	if filepath.IsAbs(s.baseDir) {
		return s.baseDir
	}
	return filepath.Join(s.repoRoot, s.baseDir)
}

// SafeBaseDir guards against an absolute WORKTREE_BASE_PATH override being
// silently applied to a repoRoot that isn't this process's own default repo
// (CD-WORKTREE-BASEDIR-CROSS-WORKSPACE-LEAK). baseAbs() returns an absolute
// baseDir as-is, ignoring repoRoot entirely — correct for the single-workspace
// case the override was designed for (this process's own repo), but when
// repoRoot is resolved per-request to a DIFFERENT (foreign) workspace, that
// same absolute path would silently swallow every workspace's worktrees into
// this process's own directory. Call this before constructing a
// WorktreeProvisioningService whenever repoRoot may not be defaultRepo.
//
// Paths are compared via filepath.Clean (not symlink-resolved): a false
// "different repo" verdict (e.g. one side reached through a symlink) merely
// falls back to the relative DefaultBaseDir — safe, since that is exactly
// the behavior everywhere WORKTREE_BASE_PATH isn't set. A false "same repo"
// verdict — the actually dangerous direction — cannot happen from a
// deterministic string comparison. A relative baseDir is always returned
// unchanged: baseAbs() already joins it under the real repoRoot correctly.
func SafeBaseDir(repoRoot, defaultRepo, baseDir string) string {
	if filepath.IsAbs(baseDir) && filepath.Clean(repoRoot) != filepath.Clean(defaultRepo) {
		return DefaultBaseDir
	}
	return baseDir
}

// Provision creates a worktree at <baseDir>/<cardId> on branch ukar/<cardId>.
// Idempotent: returns ok with Created=false if already exists.
func (s *WorktreeProvisioningService) Provision(cardID string) (ManageResult, error) {
	return s.provision(cardID, "ukar/"+cardID)
}

// ProvisionOnBranch creates a worktree at <baseDir>/<cardId> on the given
// branch instead of the default ukar/<cardId>. Callers that need to choose
// their own branch name (e.g. swarm workers) use this instead of Provision.
// Idempotent: returns ok with Created=false if already exists.
func (s *WorktreeProvisioningService) ProvisionOnBranch(cardID, branch string) (ManageResult, error) {
	if strings.TrimSpace(branch) == "" {
		branch = "ukar/" + cardID
	}
	return s.provision(cardID, branch)
}

func (s *WorktreeProvisioningService) provision(cardID, branch string) (ManageResult, error) {
	if strings.TrimSpace(cardID) == "" {
		return ManageResult{}, fmt.Errorf("card_id is required")
	}
	path := filepath.Join(s.baseAbs(), cardID)

	existing, err := s.port.List(s.repoRoot)
	if err == nil {
		for _, w := range existing {
			if w.CardID == cardID || w.Path == path {
				return ManageResult{Action: ActionProvision, CardID: cardID, Path: w.Path, Branch: w.Branch, Created: false}, nil
			}
		}
	}

	if err := s.port.Add(s.repoRoot, path, branch); err != nil {
		return ManageResult{}, fmt.Errorf("provision failed: %w", err)
	}
	return ManageResult{Action: ActionProvision, CardID: cardID, Path: path, Branch: branch, Created: true}, nil
}

// Release removes the worktree for cardID. Idempotent — returns nil if not found.
func (s *WorktreeProvisioningService) Release(cardID string) (ManageResult, error) {
	if strings.TrimSpace(cardID) == "" {
		return ManageResult{}, fmt.Errorf("card_id is required")
	}
	path := filepath.Join(s.baseAbs(), cardID)
	if err := s.port.Remove(s.repoRoot, path); err != nil {
		return ManageResult{}, fmt.Errorf("release failed: %w", err)
	}
	return ManageResult{Action: ActionRelease, CardID: cardID, Path: path}, nil
}

// PruneAll removes all worktrees under baseDir and deletes their branches.
// Every worktree whose path falls under baseDir was provisioned by this
// service (via Provision or ProvisionOnBranch, whatever the branch name), so
// its branch is safe to delete too — branch names are no longer guaranteed
// to carry the ukar/ prefix once callers use ProvisionOnBranch (e.g. swarm).
func (s *WorktreeProvisioningService) PruneAll() (ManageResult, error) {
	records, err := s.port.List(s.repoRoot)
	if err != nil {
		return ManageResult{}, fmt.Errorf("list failed: %w", err)
	}
	base := s.baseAbs()
	pruned := 0
	for _, w := range records {
		if !strings.HasPrefix(w.Path, base) {
			continue
		}
		_ = s.port.Remove(s.repoRoot, w.Path)
		if w.Branch != "" {
			_ = s.port.DeleteBranch(s.repoRoot, w.Branch)
		}
		pruned++
	}
	return ManageResult{Action: ActionPruneAll, Pruned: pruned}, nil
}

// ListActive returns all tracked worktrees under baseDir.
func (s *WorktreeProvisioningService) ListActive() (ManageResult, error) {
	records, err := s.port.List(s.repoRoot)
	if err != nil {
		return ManageResult{}, fmt.Errorf("list failed: %w", err)
	}
	base := s.baseAbs()
	var active []WorktreeRecord
	for _, w := range records {
		if strings.HasPrefix(w.Path, base) {
			active = append(active, w)
		}
	}
	if active == nil {
		active = []WorktreeRecord{}
	}
	return ManageResult{Action: ActionListActive, Records: active}, nil
}
