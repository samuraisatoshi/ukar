package main

// register_secsurf_attack.go — the read adapters of the attack_path detector (CD-SECSURF-ATTACK-PATHS). Read only.

import (
	"context"
	"fmt"
	"sort"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	secsurfaceapp "github.com/samuraisatoshi/ukar/internal/app/secsurface"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// secsurfEdges gives the ICG edges of every env of the workspace.
type secsurfEdges struct{ store *postgres.PgICGStore }

func (s secsurfEdges) Edges(ctx context.Context, workspaceID string) ([]icg.Edge, error) {
	ents, err := s.store.ListEntities(ctx, workspaceID, "", "", "")
	if err != nil {
		return nil, fmt.Errorf("entities of %s: %w", workspaceID, err)
	}
	envs := map[string]bool{}
	for _, e := range ents {
		envs[e.Env] = true
	}
	var out []icg.Edge
	for _, env := range sortedTrue(envs) {
		edges, err := s.store.ListEdgesByEnv(ctx, workspaceID, env)
		if err != nil {
			return nil, fmt.Errorf("edges of %s env %s: %w", workspaceID, env, err)
		}
		out = append(out, edges...)
	}
	return out, nil
}

// secsurfAuthModes gives the auth_mode of each manifest, keyed by the id of the ICG entity that the manifest derives.
type secsurfAuthModes struct{ deps coreDeps }

func (s secsurfAuthModes) AuthModes(ctx context.Context, workspaceID string) (map[string]deploy.AuthMode, error) {
	svc := depapp.NewManifestService(depapp.ManifestPorts{Manifests: postgres.NewPgDeployManifestRepo(s.deps.pool, workspaceID)}, s.deps.clock)
	ms, err := svc.List(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("manifests of %s: %w", workspaceID, err)
	}
	sort.Slice(ms, func(i, j int) bool { return string(ms[i].Env)+"/"+ms[i].Service < string(ms[j].Env)+"/"+ms[j].Service })
	out := map[string]deploy.AuthMode{}
	for _, m := range ms {
		id := icgapp.EntityID(string(m.Env), icgapp.ManifestEntityType(string(m.EffectiveWorkloadType())), m.Service)
		if prev, ok := out[id]; ok && prev != m.AuthMode {
			return nil, fmt.Errorf("manifests of %s: entity %s has two auth modes, %q and %q", workspaceID, id, prev, m.AuthMode)
		}
		out[id] = m.AuthMode
	}
	return out, nil
}

// secsurfAttackDeps gives the attack path readers of the check service.
func secsurfAttackDeps(deps coreDeps) (secsurfaceapp.EdgeLister, secsurfaceapp.AuthModeReader, secsurfaceapp.CodeGraphReader, secsurfaceapp.CallCoverageReader) {
	roles := postgres.NewPgEntityRoleStore(deps.pool)
	coverage := dmapp.NewCallCoverageService(postgres.NewPgExtractStateRepo(deps.pool), roles)
	return secsurfEdges{store: deps.icgStore}, secsurfAuthModes{deps: deps}, postgres.NewPgCodeGraphReader(deps.pool), coverage
}
