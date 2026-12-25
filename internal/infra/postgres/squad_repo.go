package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SquadMemberRecord mirrors one agent member persisted in agent_squads.
type SquadMemberRecord struct {
	AgentID      string   `json:"agent_id"`
	Name         string   `json:"name"`
	Capabilities []string `json:"capabilities"`
}

// SquadRecord is a workspace-scoped squad row in PostgreSQL (ADR-016).
type SquadRecord struct {
	ID          string              `json:"id"`
	WorkspaceID string              `json:"workspace_id"`
	Name        string              `json:"name"`
	Members     []SquadMemberRecord `json:"members"`
}

// PgSquadRepo persists squads strictly scoped by workspace_id.
type PgSquadRepo struct {
	pool *pgxpool.Pool
}

// NewPgSquadRepo constructs a Postgres-backed squad repository.
func NewPgSquadRepo(pool *pgxpool.Pool) *PgSquadRepo {
	return &PgSquadRepo{pool: pool}
}

func (r *PgSquadRepo) Create(ctx context.Context, workspaceID, id, name string, members []SquadMemberRecord) error {
	ws := strings.TrimSpace(workspaceID)
	if ws == "" {
		return fmt.Errorf("squad: workspace_id is required")
	}
	if members == nil {
		members = []SquadMemberRecord{}
	}
	raw, err := json.Marshal(members)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	_, err = r.pool.Exec(ctx, `
		INSERT INTO agent_squads (id, workspace_id, name, members, created_at, updated_at)
		VALUES ($1, $2, $3, $4::jsonb, $5, $5)
	`, id, ws, name, string(raw), now)
	if err != nil {
		return fmt.Errorf("squad create: %w", err)
	}
	return nil
}

func (r *PgSquadRepo) Get(ctx context.Context, workspaceID, id string) (SquadRecord, bool, error) {
	ws := strings.TrimSpace(workspaceID)
	var (
		rec SquadRecord
		raw []byte
	)
	err := r.pool.QueryRow(ctx, `
		SELECT id, workspace_id, name, members
		FROM agent_squads
		WHERE id = $1 AND lower(workspace_id) = lower($2)
	`, id, ws).Scan(&rec.ID, &rec.WorkspaceID, &rec.Name, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return SquadRecord{}, false, nil
	}
	if err != nil {
		return SquadRecord{}, false, fmt.Errorf("squad get: %w", err)
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &rec.Members); err != nil {
			return SquadRecord{}, false, fmt.Errorf("squad decode members: %w", err)
		}
	}
	if rec.Members == nil {
		rec.Members = []SquadMemberRecord{}
	}
	return rec, true, nil
}

func (r *PgSquadRepo) List(ctx context.Context, workspaceID string) ([]SquadRecord, error) {
	ws := strings.TrimSpace(workspaceID)
	rows, err := r.pool.Query(ctx, `
		SELECT id, workspace_id, name, members
		FROM agent_squads
		WHERE lower(workspace_id) = lower($1)
		ORDER BY created_at DESC
	`, ws)
	if err != nil {
		return nil, fmt.Errorf("squad list: %w", err)
	}
	defer rows.Close()
	out := []SquadRecord{}
	for rows.Next() {
		var (
			rec SquadRecord
			raw []byte
		)
		if err := rows.Scan(&rec.ID, &rec.WorkspaceID, &rec.Name, &raw); err != nil {
			return nil, err
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &rec.Members); err != nil {
				return nil, fmt.Errorf("squad decode members: %w", err)
			}
		}
		if rec.Members == nil {
			rec.Members = []SquadMemberRecord{}
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}
