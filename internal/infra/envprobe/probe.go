// Package envprobe reports the environments currently live in the runtime, so the
// durable registry (envregistry) can reconcile its rows against ground truth: a cached
// row with no live environment is an orphan; a live environment with no row is untracked
// (CD-1259, EP-121 W7). Truth comes from git worktrees (worktree.ListActive).
package envprobe

import (
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/worktree"
	worktreeinfra "github.com/samuraisatoshi/ukar/internal/infra/worktree"
)

// Probe gathers the live environment ids for a repository root. baseDir locates
// worktrees, matching the provisioners' base dir. defaultRepo is this process's
// own repo root (see worktree.SafeBaseDir) — an absolute baseDir override is
// only trusted for repoRoot == defaultRepo.
type Probe struct {
	baseDir     string
	defaultRepo string
}

// New returns a Probe backed by git worktrees.
func New(baseDir, defaultRepo string) *Probe {
	return &Probe{baseDir: baseDir, defaultRepo: defaultRepo}
}

// LiveEnvIDs returns the set of worktree env ids live in repoRoot.
func (p *Probe) LiveEnvIDs(repoRoot string) (map[string]bool, error) {
	live := map[string]bool{}
	var errs []error

	safeBaseDir := worktree.SafeBaseDir(repoRoot, p.defaultRepo, p.baseDir)
	svc := worktree.NewWorktreeProvisioningService(repoRoot, safeBaseDir, worktreeinfra.NewGitAdapter())

	if res, err := svc.ListActive(); err != nil {
		errs = append(errs, fmt.Errorf("worktree probe: %w", err))
	} else {
		for _, rec := range res.Records {
			if rec.CardID != "" {
				live[rec.CardID] = true
			}
		}
	}

	return live, errors.Join(errs...)
}
