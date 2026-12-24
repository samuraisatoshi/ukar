package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// Compile-time assertion — PgBoardRepo satisfies the BoardRepo port.
var _ kanban.BoardRepo = (*PgBoardRepo)(nil)

// PgBoardRepo is the pgx/v5 adapter for the BoardRepo port. It reads board
// columns and WIP limits from kb_columns and counts card occupancy from
// kb_cards. It is scoped to a single workspace for the card-count query. All
// SQL is fully parameterised (OWASP).
type PgBoardRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgBoardRepo returns a board repo bound to workspaceID and backed by pool.
func NewPgBoardRepo(pool *pgxpool.Pool, workspaceID string) *PgBoardRepo {
	return &PgBoardRepo{pool: pool, workspaceID: workspaceID}
}

// GetBoard returns the board (columns + WIP limits) for the given workspace,
// ordered by column position. A workspace with no configured columns yields a
// Board with an empty Columns slice (not an error).
func (r *PgBoardRepo) GetBoard(ctx context.Context, workspace string) (kanban.Board, error) {
	const q = `
SELECT status, title, wip_limit
FROM kb_columns WHERE workspace_id=$1 ORDER BY position, status`
	rows, err := r.pool.Query(ctx, q, workspace)
	if err != nil {
		return kanban.Board{}, fmt.Errorf("pg_board_repo: get_board ws=%q: %w", workspace, err)
	}
	defer rows.Close()

	board := kanban.Board{Workspace: workspace, Columns: make([]kanban.Column, 0)}
	for rows.Next() {
		var (
			status, title string
			wip           int
		)
		if err := rows.Scan(&status, &title, &wip); err != nil {
			return kanban.Board{}, fmt.Errorf("pg_board_repo: scan column: %w", err)
		}
		board.Columns = append(board.Columns, kanban.Column{
			Status: kanban.CardStatus(status),
			Title:  title,
			Limit:  kanban.WIPLimit(wip),
		})
	}
	if err := rows.Err(); err != nil {
		return kanban.Board{}, err
	}
	return board, nil
}

// CountInColumn returns the number of cards currently in the given status for
// the repo's workspace.
func (r *PgBoardRepo) CountInColumn(ctx context.Context, status kanban.CardStatus) (int, error) {
	const q = `SELECT COUNT(*) FROM kb_cards WHERE workspace_id=$1 AND status=$2`
	var n int
	if err := r.pool.QueryRow(ctx, q, r.workspaceID, string(status)).Scan(&n); err != nil {
		return 0, fmt.Errorf("pg_board_repo: count_in_column %q: %w", status, err)
	}
	return n, nil
}
