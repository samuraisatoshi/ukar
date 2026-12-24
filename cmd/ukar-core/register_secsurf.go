package main

// register_secsurf.go — wire the security surface check (CD-SECSURF-EVALUATOR).
// A load failure of the packs or the ontology does not stop ukar-core: the route then answers 503 and the log holds the cause.

import (
	"context"
	"fmt"
	"net/http"
	"sort"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	secsurfaceapp "github.com/samuraisatoshi/ukar/internal/app/secsurface"
	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	secsurfacehttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/secsurface"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	secsurfaceinfra "github.com/samuraisatoshi/ukar/internal/infra/secsurface"
	worktreeinfra "github.com/samuraisatoshi/ukar/internal/infra/worktree"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

func registerSecSurf(deps coreDeps, mux *http.ServeMux) *secsurfaceapp.CheckService {
	svc, err := buildSecSurfCheck(deps)
	if err != nil {
		deps.logger.Error("security surface check is unavailable", "err", err)
		mux.HandleFunc("POST /tools/security.surface-check", func(w http.ResponseWriter, _ *http.Request) {
			httputil.WriteError(w, http.StatusServiceUnavailable, "security surface check is unavailable: "+err.Error())
		})
		return nil
	}
	secsurfacehttp.NewHandlers(svc, deps.wsRepo.ResolveCanonicalID).Register(mux)
	return svc
}

func buildSecSurfCheck(deps coreDeps) (*secsurfaceapp.CheckService, error) {
	return buildSecSurfCheckWith(deps, postgres.NewPgSecSurfReportStore(deps.pool))
}

// buildSecSurfCheckWith builds the check service with the given report store. The baseline command gives one that does not write.
func buildSecSurfCheckWith(deps coreDeps, reports secsurfaceapp.ReportStore) (*secsurfaceapp.CheckService, error) {
	tb, err := secsurfaceapp.DefaultTBox()
	if err != nil {
		return nil, fmt.Errorf("tbox: %w", err)
	}
	packs, err := secsurfaceinfra.NewDirPackLoader(secsurfaceinfra.DefaultPackDir, tb.KnownClass).Load()
	if err != nil {
		return nil, fmt.Errorf("packs: %w", err)
	}
	rules, err := secsurfaceapp.LoadOntology(tb, secsurfaceapp.DefaultSources(), packs)
	if err != nil {
		return nil, fmt.Errorf("ontology: %w", err)
	}
	tv, err := wsapp.ParseTechVocab(ontology.TechVocabYAML)
	if err != nil {
		return nil, fmt.Errorf("tech vocabulary: %w", err)
	}
	vocab, err := secsurfaceapp.NewStackVocab(tv, tb, ontology.SecSurfaceMarkersYAML)
	if err != nil {
		return nil, fmt.Errorf("stack vocabulary: %w", err)
	}
	resolver, err := secsurfaceapp.NewStackResolver(wsapp.NewWorkspaceService(deps.wsRepo, deps.wsRepo), secsurfTypes{deps: deps}, packs, vocab)
	if err != nil {
		return nil, fmt.Errorf("stack resolver: %w", err)
	}
	scanDir, err := secsurfaceinfra.DefaultScanDir()
	if err != nil {
		return nil, err
	}
	edges, auths, code, coverage := secsurfAttackDeps(deps)
	return secsurfaceapp.NewCheckService(secsurfaceapp.CheckDeps{
		Resolver: resolver, Trees: secsurfTrees{repo: deps.wsRepo}, Reports: reports,
		Policies: icgapp.NewICGEvaluator(deps.icgStore, deps.icgPolicyStore), Scans: secsurfaceinfra.NewScanDir(scanDir),
		Entities: secsurfEntities{store: deps.icgStore}, Rules: rules, TBox: tb, Packs: packs,
		Edges: edges, Auth: auths, Code: code, Coverage: coverage, ParseEdgeAuth: secsurfaceinfra.ParseEdgeAuth,
	})
}

// secsurfTrees opens the git checkout of a workspace, as worktreeinfra.ResolveRepoRoot resolves it. It never guesses.
type secsurfTrees struct{ repo *postgres.PgWorkspaceRepo }

func (t secsurfTrees) Open(ctx context.Context, workspaceID string) (secsurfaceapp.TreeReader, error) {
	w, err := t.repo.FindByID(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("workspace %s: %w", workspaceID, err)
	}
	if w == nil {
		return nil, fmt.Errorf("workspace %s is not registered", workspaceID)
	}
	root, err := worktreeinfra.ResolveRepoRoot(w.GitRoot, w.Directory)
	if err != nil {
		return nil, fmt.Errorf("workspace %s: %w", workspaceID, err)
	}
	return secsurfaceinfra.NewGitTreeReader(root), nil
}

// secsurfEntities lists the stored ICG entities of a workspace.
type secsurfEntities struct{ store *postgres.PgICGStore }

func (e secsurfEntities) Entities(ctx context.Context, workspaceID string) ([]icg.Entity, error) {
	return e.store.ListEntities(ctx, workspaceID, "", "", "")
}

// secsurfTypes gives the ICG types of the workspace manifests and entities. A store error is an error, never an empty list.
type secsurfTypes struct{ deps coreDeps }

func (s secsurfTypes) ManifestTypes(ctx context.Context, workspaceID string) ([]string, error) {
	svc := depapp.NewManifestService(depapp.ManifestPorts{Manifests: postgres.NewPgDeployManifestRepo(s.deps.pool, workspaceID)}, s.deps.clock)
	ms, err := svc.List(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("manifests of %s: %w", workspaceID, err)
	}
	set := map[string]bool{}
	for _, m := range ms {
		set[icgapp.ManifestEntityType(string(m.EffectiveWorkloadType()))] = true
	}
	return sortedTrue(set), nil
}

func (s secsurfTypes) EntityTypes(ctx context.Context, workspaceID string) ([]string, error) {
	ents, err := s.deps.icgStore.ListEntities(ctx, workspaceID, "", "", "")
	if err != nil {
		return nil, fmt.Errorf("entities of %s: %w", workspaceID, err)
	}
	set := map[string]bool{}
	for _, e := range ents {
		set[e.TypeID] = true
	}
	return sortedTrue(set), nil
}

func sortedTrue(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
