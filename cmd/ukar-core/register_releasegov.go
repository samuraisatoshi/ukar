package main

// register_releasegov.go — wire releasegov HTTP routes (CD-RELGOV-02).

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	releasegovapp "github.com/samuraisatoshi/ukar/internal/app/releasegov"
	secsurfaceapp "github.com/samuraisatoshi/ukar/internal/app/secsurface"
	releasegovhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/releasegov"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	releasegovinfra "github.com/samuraisatoshi/ukar/internal/infra/releasegov"
	worktreeinfra "github.com/samuraisatoshi/ukar/internal/infra/worktree"
)

func registerReleaseGov(deps coreDeps, mux *http.ServeMux, secSvc *secsurfaceapp.CheckService) releasegovapp.ReceiptStore {
	receipts := releasegovinfra.NewMemoryReceiptStore()
	resolveRoot := func(ctx context.Context, workspaceID string) (string, error) {
		w, err := deps.wsRepo.FindByID(ctx, workspaceID)
		if err != nil {
			return "", fmt.Errorf("workspace %s: %w", workspaceID, err)
		}
		if w == nil {
			return "", fmt.Errorf("workspace %s is not registered", workspaceID)
		}
		return worktreeinfra.ResolveRepoRoot(w.GitRoot, w.Directory)
	}
	var secChecker releasegovapp.SecSurfaceChecker
	if secSvc != nil {
		secChecker = secSurfaceAdapter{svc: secSvc}
	}
	var stackVerifier releasegovapp.StackVerifier
	var landerVerifier releasegovapp.LanderVerifier
	if deps.pool != nil {
		stackVerifier = stackVerdictAdapter{svc: kbapp.NewStackVerdictService(postgres.NewPgStackVerdictRepo(deps.pool), nil)}
		landerVerifier = landerVerifierAdapter{repo: postgres.NewPgOrgLanderRepo(deps.pool)}
	}
	svc, err := releasegovapp.NewService(releasegovapp.Deps{
		Inspector:  releasegovinfra.NewGitInspector(resolveRoot),
		Parser:     releasegovinfra.YAMLPolicyParser{},
		SecSurface: secChecker,
		Stack:      stackVerifier,
		Lander:     landerVerifier,
		Receipts:   receipts,
		Pusher:     releasegovinfra.GitPusher{},
		GitHub:     releasegovinfra.GHClient{},
	})
	if err != nil {
		deps.logger.Error("release governance is unavailable", "err", err)
		unavailable := func(w http.ResponseWriter, _ *http.Request) {
			httputil.WriteError(w, http.StatusServiceUnavailable, "release governance is unavailable: "+err.Error())
		}
		for _, route := range []string{
			"POST /tools/release.preflight",
			"POST /tools/release.policy-check",
			"POST /tools/release.push",
			"POST /tools/github.pr-create",
			"POST /tools/github.pr-merge",
			"POST /tools/github.repo-harden",
		} {
			mux.HandleFunc(route, unavailable)
		}
		return receipts
	}
	releasegovhttp.NewHandlers(svc, deps.wsRepo.ResolveCanonicalID).Register(mux)
	return receipts
}

type secSurfaceAdapter struct{ svc *secsurfaceapp.CheckService }

func (a secSurfaceAdapter) CheckCommit(ctx context.Context, workspaceID, sha string) (releasegovapp.SecSurfaceSummary, error) {
	out, err := a.svc.Check(ctx, workspaceID, sha)
	if err != nil {
		return releasegovapp.SecSurfaceSummary{}, err
	}
	critHigh := 0
	for _, f := range out.Failing {
		if strings.HasPrefix(f, "critical ") || strings.HasPrefix(f, "high ") {
			critHigh++
		}
	}
	return releasegovapp.SecSurfaceSummary{
		Clean:              out.Summary.Clean,
		CriticalOrHighFail: critHigh,
		Failing:            out.Failing,
		Ref:                out.Ref,
	}, nil
}

type stackVerdictAdapter struct{ svc *kbapp.StackVerdictService }

func (a stackVerdictAdapter) Verify(ctx context.Context, workspaceID, repoRoot, baseRef, headRef string) (releasegovapp.StackVerifySummary, error) {
	ev, err := a.svc.VerifyStack(ctx, workspaceID, repoRoot, baseRef, headRef)
	if err != nil {
		return releasegovapp.StackVerifySummary{}, err
	}
	return releasegovapp.StackVerifySummary{
		AllVerified:     ev.ReadyToLand,
		CeilingSHA:      ev.CeilingSHA,
		UnverifiedCount: ev.TotalCommits - ev.VerifiedContiguous,
	}, nil
}

type landerVerifierAdapter struct{ repo *postgres.PgOrgLanderRepo }

func (a landerVerifierAdapter) CheckBranchLanding(ctx context.Context, workspaceID, targetBranch string) (releasegovapp.LanderSummary, error) {
	items, err := a.repo.List(ctx, workspaceID, targetBranch, "")
	if err != nil {
		return releasegovapp.LanderSummary{}, err
	}
	for _, it := range items {
		if (it.Status == "verifying" || it.Status == "landed") && strings.TrimSpace(it.LanderID) != "" {
			return releasegovapp.LanderSummary{
				Verified:  true,
				LanderID:  it.LanderID,
				LandingID: it.ID,
			}, nil
		}
	}
	return releasegovapp.LanderSummary{Verified: false}, nil
}
