package envset

import (
	"errors"

	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
)

const (
	defaultListLimit = 20
	maxListLimit     = 200
	maxSnapshotVars  = 1000
)

func isNotFound(err error) bool         { return errors.Is(err, envsnap.ErrConfigNotFound) }
func isSnapshotNotFound(err error) bool { return errors.Is(err, envsnap.ErrSnapshotNotFound) }

// hashPtrToStr converts an optional SnapshotHash into an optional string,
// copying the value so callers cannot mutate domain-owned state.
func hashPtrToStr(h *envsnap.SnapshotHash) *string {
	if h == nil {
		return nil
	}
	s := string(*h)
	return &s
}

// clampLimit normalises a caller-supplied page size to [1, maxListLimit].
func clampLimit(limit int) int {
	if limit <= 0 {
		return defaultListLimit
	}
	if limit > maxListLimit {
		return maxListLimit
	}
	return limit
}

// toMeta projects a domain snapshot to value-free metadata, flagging the
// baseline when its hash matches baselineHash.
func toMeta(s envsnap.EnvSnapshot, baselineHash *envsnap.SnapshotHash) SnapshotMeta {
	return SnapshotMeta{
		SnapshotHash: string(s.Hash()),
		Seq:          s.Seq(),
		KeyCount:     s.EntryCount(),
		CreatedAt:    s.CreatedAt(),
		IsBaseline:   baselineHash != nil && *baselineHash == s.Hash(),
	}
}
