package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

var _ vector.OracleGetter = (*PgOracleStore)(nil)

// GetOracle reads one oracle row by ID with its metadata (the ref:oracle read,
// CD-UKAR-RECEIPT-REFERENCE-CONTRACT). A missing ID is found=false, not an error.
func (s *PgOracleStore) GetOracle(ctx context.Context, id string) (vector.Match, bool, error) {
	var metaJSON []byte
	err := s.pool.QueryRow(ctx, `SELECT metadata FROM oracle_embeddings WHERE id = $1`, id).Scan(&metaJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return vector.Match{}, false, nil
	}
	if err != nil {
		return vector.Match{}, false, fmt.Errorf("oracle_vectorstore: get id=%q: %w", id, err)
	}
	var meta map[string]string
	if err := json.Unmarshal(metaJSON, &meta); err != nil {
		return vector.Match{}, false, fmt.Errorf("oracle_vectorstore: unmarshal metadata id=%q: %w", id, err)
	}
	return vector.Match{ID: id, Metadata: meta}, true, nil
}
