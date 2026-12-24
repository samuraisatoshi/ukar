package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// OracleGuideRelatedToolsLister lists, per indexed oracle guide, the
// related_tools names declared in its frontmatter (OracleChunker propagates
// the same related_tools value to every chunk of a guide — see
// buildOracleMeta in internal/infra/chunker/oracle_chunker.go). Implements
// oracleaudit.GuideRelatedToolsSource structurally.
type OracleGuideRelatedToolsLister struct {
	pool *pgxpool.Pool
}

// NewOracleGuideRelatedToolsLister returns a lister backed by pool.
func NewOracleGuideRelatedToolsLister(pool *pgxpool.Pool) *OracleGuideRelatedToolsLister {
	return &OracleGuideRelatedToolsLister{pool: pool}
}

// ListGuideRelatedTools returns source_guide -> related_tools names, one
// entry per guide, using each guide's most-recently-indexed chunk (DISTINCT
// ON + created_at DESC) so a partial/mixed reindex batch can't blend stale
// and fresh related_tools values for the same guide.
func (l *OracleGuideRelatedToolsLister) ListGuideRelatedTools(ctx context.Context) (map[string][]string, error) {
	const q = `
SELECT DISTINCT ON (metadata->>'source_guide')
    metadata->>'source_guide' AS sg,
    metadata->>'related_tools' AS related_tools
FROM oracle_embeddings
WHERE metadata->>'source_guide' IS NOT NULL AND metadata->>'source_guide' != ''
ORDER BY metadata->>'source_guide', created_at DESC`

	rows, err := l.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("oracle_related_tools_lister: query: %w", err)
	}
	defer rows.Close()

	result := make(map[string][]string)
	for rows.Next() {
		var sg string
		var relatedJSON *string
		if err := rows.Scan(&sg, &relatedJSON); err != nil {
			return nil, fmt.Errorf("oracle_related_tools_lister: scan row: %w", err)
		}

		var tools []string
		if relatedJSON != nil && *relatedJSON != "" {
			// Malformed metadata shouldn't fail the whole audit — treat as no
			// related_tools declared for this guide (it'll surface via
			// oracle.audit's own frontmatter validation instead).
			_ = json.Unmarshal([]byte(*relatedJSON), &tools)
		}
		result[sg] = tools
	}
	return result, rows.Err()
}

// ListGuidePrimaryTools returns source_guide -> the DISTINCT tool_name values
// carried by that guide's own chunks (derived by OracleChunker from each H2
// section slug — see deriveOracleChunkType in
// internal/infra/chunker/oracle_chunker.go). Unlike ListGuideRelatedTools,
// this is not restricted to one row per guide: a guide's chunks legitimately
// share a single tool_name (single-tool guide) or span several (umbrella
// guide), and DISTINCT at the SQL level already dedupes repeats across a
// guide's overview/parameters/example/errors/antipatterns chunks. Implements
// oracleaudit.GuidePrimaryToolsSource structurally.
func (l *OracleGuideRelatedToolsLister) ListGuidePrimaryTools(ctx context.Context) (map[string][]string, error) {
	const q = `
SELECT DISTINCT metadata->>'source_guide' AS sg, metadata->>'tool_name' AS tool_name
FROM oracle_embeddings
WHERE metadata->>'source_guide' IS NOT NULL AND metadata->>'source_guide' != ''
  AND metadata->>'tool_name' IS NOT NULL AND metadata->>'tool_name' != ''`

	rows, err := l.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("oracle_related_tools_lister: primary tools query: %w", err)
	}
	defer rows.Close()

	result := make(map[string][]string)
	for rows.Next() {
		var sg, toolName string
		if err := rows.Scan(&sg, &toolName); err != nil {
			return nil, fmt.Errorf("oracle_related_tools_lister: scan primary tools row: %w", err)
		}
		result[sg] = append(result[sg], toolName)
	}
	return result, rows.Err()
}
