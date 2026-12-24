package oraclemiss

import (
	"context"
	"time"
)

// DefaultThreshold is used when NewMissRecorder receives threshold <= 0.
const DefaultThreshold = 0.45

// missWriteTimeout bounds the detached background write so a stalled
// connection can't leak a goroutine indefinitely.
const missWriteTimeout = 5 * time.Second

// MissRecorder detects oracle-search queries that returned weak or no
// results and persists them asynchronously for later gap analysis. It never
// affects the caller: RecordIfMiss returns immediately, and any write
// failure or panic inside the background goroutine is swallowed — telemetry
// must never break a real search response.
type MissRecorder struct {
	writer    MissWriter
	threshold float64
}

// NewMissRecorder wires a MissRecorder. threshold <= 0 falls back to
// DefaultThreshold (0.45); a nil writer makes RecordIfMiss a no-op.
func NewMissRecorder(writer MissWriter, threshold float64) *MissRecorder {
	if threshold <= 0 {
		threshold = DefaultThreshold
	}
	return &MissRecorder{writer: writer, threshold: threshold}
}

// RecordIfMiss fires a best-effort background write when bestScore is below
// the configured threshold, or hadResults is false (empty result set). The
// write runs fully detached from the caller (mirrors oracle.reindex's
// pattern in internal/infra/httpapi/oracle/handler_reindex.go) so the HTTP
// response connection closing can never cancel it mid-flight, and a nil
// receiver or writer is a safe no-op so callers never need a nil-check.
func (r *MissRecorder) RecordIfMiss(query string, bestScore float64, hadResults bool, workspaceID string) {
	if r == nil || r.writer == nil || query == "" {
		return
	}
	if hadResults && bestScore >= r.threshold {
		return
	}
	go func() {
		defer func() { _ = recover() }()
		ctx, cancel := context.WithTimeout(context.Background(), missWriteTimeout)
		defer cancel()
		_ = r.writer.SaveMiss(ctx, Miss{
			Query:       query,
			BestScore:   bestScore,
			WorkspaceID: workspaceID,
			CreatedAt:   time.Now().UTC(),
		})
	}()
}
