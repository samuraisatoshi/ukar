package envsnap

import (
	"errors"
	"fmt"
)

var (
	ErrConfigNotFound        = errors.New("envsnap: environment config not found")
	ErrConfigAlreadyDeleted  = errors.New("envsnap: environment config is already deleted")
	ErrConfigIDRequired      = errors.New("envsnap: environment config ID is required")
	ErrWorkspaceIDRequired   = errors.New("envsnap: workspace ID is required")
	ErrInvalidConfigName     = errors.New("envsnap: config name must be 1-128 printable ASCII chars")

	ErrSnapshotNotFound      = errors.New("envsnap: snapshot not found")
	ErrSnapshotAlreadyExists = errors.New("envsnap: snapshot with this hash already exists")
	ErrInvalidSnapshotHash   = errors.New("envsnap: snapshot hash must be 64 lowercase hex chars")
	ErrBaselineNotSet        = errors.New("envsnap: no baseline configured for this environment")
	ErrBaselineSnapshotGone  = errors.New("envsnap: baseline snapshot no longer exists; reconfigure baseline")

	ErrTooManyEntries       = errors.New("envsnap: snapshot exceeds maximum 1000 entries")
	ErrPayloadTooLarge      = errors.New("envsnap: snapshot payload exceeds 1 MB limit")
	ErrValueTooLarge        = errors.New("envsnap: entry value exceeds 32 KB limit")
	ErrInvalidEnvKey        = errors.New("envsnap: env key must match ^[A-Z_][A-Z0-9_]{0,255}$")

	ErrInvalidMergeStrategy = errors.New("envsnap: invalid merge strategy; must be overwrite|additive|selective")
	ErrVersionConflict      = errors.New("envsnap: version conflict; re-fetch latest snapshot and retry merge")

	ErrBaselineReasonRequired = errors.New("envsnap: baseline change requires a non-empty reason")
)

// ErrUnresolvedConflict is returned by selective merge when keys have conflicts
// and no resolution was supplied for them.
type ErrUnresolvedConflict struct {
	Keys []EnvKey
}

func (e ErrUnresolvedConflict) Error() string {
	return fmt.Sprintf("envsnap: merge conflict on %d key(s): %v; supply resolutions map", len(e.Keys), e.Keys)
}
