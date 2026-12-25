package main

import (
	"context"
	"fmt"
	"sync"

	provisionapp "github.com/samuraisatoshi/ukar/internal/app/provision"
	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/worktree"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	worktreeinfra "github.com/samuraisatoshi/ukar/internal/infra/worktree"
)

// workspaceWorktreeResolver resolves a workspace-scoped WorkerProvisioner
// dynamically from the request's workspace_id (ADR-016). Fails closed when the
// workspace is unknown or has an invalid GitRoot — never uses daemon boot CWD.
type workspaceWorktreeResolver struct {
	wsRepo  workspace.WorkspaceRepository
	baseDir string
	envRec  interface {
		SetRecorder(workspaceID string, p *swarmapp.SelectorProvisioner)
	}
	mu    sync.Mutex
	cache map[string]cachedWsProv
}

type cachedWsProv struct {
	repoRoot string
	prov     *swarmapp.SelectorProvisioner
}

func newWorkspaceWorktreeResolver(
	wsRepo workspace.WorkspaceRepository,
	baseDir string,
	attachRecorder func(workspaceID string, p *swarmapp.SelectorProvisioner),
) *workspaceWorktreeResolver {
	r := &workspaceWorktreeResolver{
		wsRepo:  wsRepo,
		baseDir: baseDir,
		cache:   make(map[string]cachedWsProv),
	}
	if attachRecorder != nil {
		r.envRec = recorderFunc(attachRecorder)
	}
	return r
}

type recorderFunc func(workspaceID string, p *swarmapp.SelectorProvisioner)

func (f recorderFunc) SetRecorder(workspaceID string, p *swarmapp.SelectorProvisioner) {
	f(workspaceID, p)
}

func (r *workspaceWorktreeResolver) Resolve(ctx context.Context, workspaceID string) (swarmapp.WorkerProvisioner, string, error) {
	if r.wsRepo == nil {
		return nil, "", fmt.Errorf("workspace repository unavailable")
	}
	ws, err := r.wsRepo.FindByID(ctx, workspaceID)
	if err != nil {
		return nil, "", err
	}
	repoRoot, err := worktreeinfra.ResolveRepoRoot(ws.GitRoot, ws.Directory)
	if err != nil {
		return nil, "", fmt.Errorf("resolve repo root for workspace %q: %w", ws.ID.String(), err)
	}
	key := ws.ID.String()
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.cache[key]; ok && c.repoRoot == repoRoot {
		return c.prov, repoRoot, nil
	}
	wtSvc := worktree.NewWorktreeProvisioningService(repoRoot, r.baseDir, worktreeinfra.NewGitAdapter())
	sel := provisionapp.NewSelector(provisionapp.NewWorktreeAdapter(wtSvc))
	prov := swarmapp.NewSelectorProvisioner(sel)
	if r.envRec != nil {
		r.envRec.SetRecorder(key, prov)
	}
	r.cache[key] = cachedWsProv{repoRoot: repoRoot, prov: prov}
	return prov, repoRoot, nil
}
