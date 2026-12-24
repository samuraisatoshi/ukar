package envsnap

import (
	"context"
	"time"
)

// Clock is the time port — injected so the domain is deterministic in tests.
type Clock interface {
	Now() time.Time
}

// Hasher computes the canonical SHA-256 hash of an entry set.
// The domain stores the hash as a typed VO but never computes it;
// the algorithm (sha256-sorted-kv-v1) lives in the infra layer.
type Hasher interface {
	CanonicalHash(entries []EnvEntry) (SnapshotHash, error)
}

// EnvConfigRepo manages mutable environment config records.
type EnvConfigRepo interface {
	Save(ctx context.Context, cfg EnvConfig) error
	FindByID(ctx context.Context, id EnvConfigID, workspaceID string) (EnvConfig, error)
	FindByName(ctx context.Context, name, workspaceID string) (EnvConfig, error)
	ListByWorkspace(ctx context.Context, workspaceID string, includeDeleted bool) ([]EnvConfig, error)
	Update(ctx context.Context, cfg EnvConfig) error
}

// EnvSnapshotRepo is append-only — no Update or Delete methods exposed.
type EnvSnapshotRepo interface {
	Append(ctx context.Context, snap EnvSnapshot) (int64, error) // returns server-assigned seq
	FindByHash(ctx context.Context, hash SnapshotHash, configID EnvConfigID) (EnvSnapshot, error)
	FindLatest(ctx context.Context, configID EnvConfigID) (EnvSnapshot, error)
	ListByConfig(ctx context.Context, configID EnvConfigID, limit int, cursor *SnapshotCursor) ([]EnvSnapshot, *SnapshotCursor, error)
}

// EnvMergeResolutionRepo persists per-key merge resolutions for audit.
type EnvMergeResolutionRepo interface {
	Save(ctx context.Context, snapshotHash SnapshotHash, resolutions map[EnvKey]string) error
	FindBySnapshot(ctx context.Context, snapshotHash SnapshotHash) (map[EnvKey]string, error)
}

// SnapshotCursor is an opaque pagination cursor for snapshot listings.
type SnapshotCursor struct {
	Seq  int64
	Hash SnapshotHash
}
