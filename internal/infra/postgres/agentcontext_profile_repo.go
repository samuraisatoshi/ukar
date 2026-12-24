package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/agentcontext"
)

// Compile-time assertion — PgAgentContextProfileRepo satisfies the port.
var _ agentcontext.ProfileRepository = (*PgAgentContextProfileRepo)(nil)

// PgAgentContextProfileRepo is the pgx/v5 adapter for EpicAgentProfile/
// CardAgentProfile, scoped to a single workspace.
type PgAgentContextProfileRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgAgentContextProfileRepo returns a repo bound to workspaceID.
func NewPgAgentContextProfileRepo(pool *pgxpool.Pool, workspaceID string) *PgAgentContextProfileRepo {
	return &PgAgentContextProfileRepo{pool: pool, workspaceID: workspaceID}
}

func (r *PgAgentContextProfileRepo) GetEpicProfile(ctx context.Context, epicID string) (agentcontext.EpicAgentProfile, error) {
	const q = `SELECT skills, learnings, dos, donts, updated_at FROM kb_epic_agent_profiles
		WHERE epic_id=$1 AND workspace_id=$2`
	var skills, learnings, dos, donts []byte
	var p agentcontext.EpicAgentProfile
	err := r.pool.QueryRow(ctx, q, epicID, r.workspaceID).Scan(&skills, &learnings, &dos, &donts, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return agentcontext.EpicAgentProfile{}, agentcontext.ErrNotFound
	}
	if err != nil {
		return agentcontext.EpicAgentProfile{}, fmt.Errorf("agentcontext.pg: get epic profile id=%q: %w", epicID, err)
	}
	p.EpicID = epicID
	_ = json.Unmarshal(skills, &p.Skills)
	_ = json.Unmarshal(learnings, &p.Learnings)
	_ = json.Unmarshal(dos, &p.Dos)
	_ = json.Unmarshal(donts, &p.Donts)
	return p, nil
}

func (r *PgAgentContextProfileRepo) UpsertEpicProfile(ctx context.Context, p agentcontext.EpicAgentProfile) error {
	skills, _ := json.Marshal(nonNil(p.Skills))
	learnings, _ := json.Marshal(nonNil(p.Learnings))
	dos, _ := json.Marshal(nonNil(p.Dos))
	donts, _ := json.Marshal(nonNil(p.Donts))
	const q = `
INSERT INTO kb_epic_agent_profiles (epic_id, workspace_id, skills, learnings, dos, donts, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (epic_id, workspace_id) DO UPDATE SET
    skills=EXCLUDED.skills, learnings=EXCLUDED.learnings, dos=EXCLUDED.dos,
    donts=EXCLUDED.donts, updated_at=EXCLUDED.updated_at`
	if _, err := r.pool.Exec(ctx, q, p.EpicID, r.workspaceID, skills, learnings, dos, donts, p.UpdatedAt); err != nil {
		return fmt.Errorf("agentcontext.pg: upsert epic profile id=%q: %w", p.EpicID, err)
	}
	return nil
}

func (r *PgAgentContextProfileRepo) GetCardProfile(ctx context.Context, cardID string) (agentcontext.CardAgentProfile, error) {
	const q = `SELECT skills, learnings, dos, donts, updated_at FROM kb_card_agent_profiles
		WHERE card_id=$1 AND workspace_id=$2`
	var skills, learnings, dos, donts []byte
	var p agentcontext.CardAgentProfile
	err := r.pool.QueryRow(ctx, q, cardID, r.workspaceID).Scan(&skills, &learnings, &dos, &donts, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return agentcontext.CardAgentProfile{}, agentcontext.ErrNotFound
	}
	if err != nil {
		return agentcontext.CardAgentProfile{}, fmt.Errorf("agentcontext.pg: get card profile id=%q: %w", cardID, err)
	}
	p.CardID = cardID
	_ = json.Unmarshal(skills, &p.Skills)
	_ = json.Unmarshal(learnings, &p.Learnings)
	_ = json.Unmarshal(dos, &p.Dos)
	_ = json.Unmarshal(donts, &p.Donts)
	return p, nil
}

func (r *PgAgentContextProfileRepo) UpsertCardProfile(ctx context.Context, p agentcontext.CardAgentProfile) error {
	skills, _ := json.Marshal(nonNil(p.Skills))
	learnings, _ := json.Marshal(nonNil(p.Learnings))
	dos, _ := json.Marshal(nonNil(p.Dos))
	donts, _ := json.Marshal(nonNil(p.Donts))
	const q = `
INSERT INTO kb_card_agent_profiles (card_id, workspace_id, skills, learnings, dos, donts, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (card_id, workspace_id) DO UPDATE SET
    skills=EXCLUDED.skills, learnings=EXCLUDED.learnings, dos=EXCLUDED.dos,
    donts=EXCLUDED.donts, updated_at=EXCLUDED.updated_at`
	if _, err := r.pool.Exec(ctx, q, p.CardID, r.workspaceID, skills, learnings, dos, donts, p.UpdatedAt); err != nil {
		return fmt.Errorf("agentcontext.pg: upsert card profile id=%q: %w", p.CardID, err)
	}
	return nil
}

// nonNil normalizes a nil slice to an empty one so JSON marshals to '[]', not
// 'null' — keeps the JSONB columns queryable/predictable.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
