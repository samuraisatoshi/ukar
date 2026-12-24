package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// The large-workspace corpus search needs pgvector's iterative index scan, introduced in 0.8.0
// (hnsw.iterative_scan, hnsw.max_scan_tuples). Without it a filtered scan starves silently, so an older
// extension fails the search with a message that names the requirement (scope doc, Decision 22).

const (
	pgvectorIterativeMajor = 0
	pgvectorIterativeMinor = 8
)

// ErrPgvectorTooOld is returned by a large-workspace corpus search when the installed pgvector
// extension does not support iterative index scans.
var ErrPgvectorTooOld = errors.New("postgres: pgvector is too old for the large-workspace corpus search")

// pgvectorSupportsIterativeScan reports whether an extension version such as "0.8.6" is at least 0.8.0.
func pgvectorSupportsIterativeScan(version string) (bool, error) {
	parts := strings.Split(strings.TrimSpace(version), ".")
	if len(parts) < 2 {
		return false, fmt.Errorf("postgres: unreadable pgvector version %q", version)
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil {
		return false, fmt.Errorf("postgres: unreadable pgvector version %q", version)
	}
	minor, err := strconv.Atoi(parts[1])
	if err != nil {
		return false, fmt.Errorf("postgres: unreadable pgvector version %q", version)
	}
	return major > pgvectorIterativeMajor || (major == pgvectorIterativeMajor && minor >= pgvectorIterativeMinor), nil
}

func (s *PgCorpusSearcher) readPgvectorVersion(ctx context.Context) (string, error) {
	var v string
	if err := s.pool.QueryRow(ctx, `SELECT extversion FROM pg_extension WHERE extname = 'vector'`).Scan(&v); err != nil {
		return "", fmt.Errorf("postgres: read the pgvector version (is the vector extension installed?): %w", err)
	}
	return v, nil
}

// requireIterativeScan checks once, and remembers a pass, that the installed pgvector supports iterative
// index scans. A failed check is not remembered: an upgrade takes effect without a restart.
func (s *PgCorpusSearcher) requireIterativeScan(ctx context.Context) error {
	if s.iterativeOK.Load() {
		return nil
	}
	version, err := s.pgvectorVersion(ctx)
	if err != nil {
		return err
	}
	ok, err := pgvectorSupportsIterativeScan(version)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: found %s, need 0.8.0 or newer for iterative index scans; install a newer pgvector and run ALTER EXTENSION vector UPDATE",
			ErrPgvectorTooOld, version)
	}
	s.iterativeOK.Store(true)
	return nil
}
