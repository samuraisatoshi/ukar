// Package oraclemiss — ports.go
// MissRecorder and GapsReportService (CD-ORACLE-MISS-TELEMETRY / CT-ORAMISS-1)
// close the oracle learning loop: log queries the oracle answered poorly,
// then cluster them into a prioritized documentation-gap queue. Ports are
// narrow and consumer-defined; the concrete adapter is
// internal/infra/postgres.PgOracleMissRepo.
package oraclemiss

import (
	"context"
	"time"
)

// Miss records a single oracle-search query whose best result score fell
// below the configured threshold, or that returned no results at all.
type Miss struct {
	Query       string
	BestScore   float64
	WorkspaceID string
	CreatedAt   time.Time
}

// MissWriter persists a Miss. Implementations must be safe to call from a
// detached background goroutine (see MissRecorder.RecordIfMiss).
type MissWriter interface {
	SaveMiss(ctx context.Context, m Miss) error
}

// MissLister returns recorded misses for gap analysis (oracle.gaps-report).
type MissLister interface {
	ListMisses(ctx context.Context) ([]Miss, error)
}
