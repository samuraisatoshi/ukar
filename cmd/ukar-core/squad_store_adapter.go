package main

import (
	"context"

	agentshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/agents"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// pgSquadStoreAdapter bridges postgres.PgSquadRepo to agentshttp.SquadStore.
type pgSquadStoreAdapter struct {
	repo *postgres.PgSquadRepo
}

func newPgSquadStoreAdapter(repo *postgres.PgSquadRepo) *pgSquadStoreAdapter {
	return &pgSquadStoreAdapter{repo: repo}
}

var _ agentshttp.SquadStore = (*pgSquadStoreAdapter)(nil)

func (a *pgSquadStoreAdapter) Create(ctx context.Context, sq agentshttp.SquadDef) error {
	members := make([]postgres.SquadMemberRecord, len(sq.Members))
	for i, m := range sq.Members {
		members[i] = postgres.SquadMemberRecord{
			AgentID:      m.AgentID,
			Name:         m.Name,
			Capabilities: m.Capabilities,
		}
	}
	return a.repo.Create(ctx, sq.WorkspaceID, sq.ID, sq.Name, members)
}

func (a *pgSquadStoreAdapter) Get(ctx context.Context, workspaceID, id string) (agentshttp.SquadDef, bool, error) {
	rec, ok, err := a.repo.Get(ctx, workspaceID, id)
	if err != nil || !ok {
		return agentshttp.SquadDef{}, ok, err
	}
	return toHTTPSquadDef(rec), true, nil
}

func (a *pgSquadStoreAdapter) List(ctx context.Context, workspaceID string) ([]agentshttp.SquadDef, error) {
	recs, err := a.repo.List(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]agentshttp.SquadDef, len(recs))
	for i, rec := range recs {
		out[i] = toHTTPSquadDef(rec)
	}
	return out, nil
}

func toHTTPSquadDef(rec postgres.SquadRecord) agentshttp.SquadDef {
	members := make([]agentshttp.SquadMember, len(rec.Members))
	for i, m := range rec.Members {
		members[i] = agentshttp.SquadMember{
			AgentID:      m.AgentID,
			Name:         m.Name,
			Capabilities: m.Capabilities,
		}
	}
	return agentshttp.SquadDef{
		ID:          rec.ID,
		WorkspaceID: rec.WorkspaceID,
		Name:        rec.Name,
		Members:     members,
	}
}
