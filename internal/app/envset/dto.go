package envset

import "time"

// ── commands (writes) ─────────────────────────────────────────────────────────

// CreateCommand requests an idempotent EnvConfig creation. Init is an alias.
type CreateCommand struct {
	WorkspaceID string
	Name        string
}

// SnapshotCommand appends a content-addressed snapshot of Vars to a config.
type SnapshotCommand struct {
	WorkspaceID string
	ConfigID    string
	Vars        map[string]string
}

// MergeCommand merges a source snapshot into a target config's latest snapshot.
type MergeCommand struct {
	WorkspaceID    string
	TargetConfigID string
	SourceConfigID string // owner of SourceHash; defaults to TargetConfigID
	SourceHash     string
	Strategy       string // overwrite | additive | selective | deep
	Resolutions    map[string]string
	ExpectedSeq    int64 // optimistic lock against target's latest seq
	DryRun         bool
}

// DeleteCommand soft-deletes a config (snapshots are retained, append-only).
type DeleteCommand struct {
	WorkspaceID string
	ConfigID    string
	Confirm     bool
}

// BaselineCommand sets (or clears, when SnapshotHash is nil) the baseline.
type BaselineCommand struct {
	WorkspaceID  string
	ConfigID     string
	SnapshotHash *string
	Reason       string
}

// ── queries (reads) ───────────────────────────────────────────────────────────

// ListQuery pages a config's snapshot history (metadata only).
type ListQuery struct {
	WorkspaceID string
	ConfigID    string
	Limit       int
	Cursor      string
}

// GetQuery fetches a single snapshot's (masked) variables.
type GetQuery struct {
	WorkspaceID  string
	ConfigID     string
	SnapshotHash string
}

// StatusQuery requests current/baseline/drift status for a config.
type StatusQuery struct {
	WorkspaceID string
	ConfigID    string
}

// HistoryQuery is ListQuery's twin for the status tool's history mode.
type HistoryQuery = ListQuery

// ── results ───────────────────────────────────────────────────────────────────

// SnapshotMeta is value-free snapshot metadata, safe to return in any output.
type SnapshotMeta struct {
	SnapshotHash string
	Seq          int64
	KeyCount     int
	CreatedAt    time.Time
	IsBaseline   bool
}

// CreateResult reports a created or pre-existing config.
type CreateResult struct {
	ConfigID       string
	Name           string
	CreatedAt      time.Time
	AlreadyExisted bool
}

// SnapshotResult reports the appended (or pre-existing) snapshot — no values.
type SnapshotResult struct {
	SnapshotHash   string
	Seq            int64
	KeyCount       int
	CreatedAt      time.Time
	AlreadyExisted bool
}

// ListResult is a page of snapshot metadata.
type ListResult struct {
	Snapshots  []SnapshotMeta
	NextCursor string
}

// GetResult carries masked variable values (sensitive keys → "***").
type GetResult struct {
	SnapshotHash string
	Seq          int64
	CreatedAt    time.Time
	Vars         map[string]string
	KeyCount     int
}

// DriftEntry is one masked key-level difference vs baseline.
type DriftEntry struct {
	Key           string
	BaselineValue string
	CurrentValue  string
	Kind          string
}

// DriftInfo summarises drift; Status ∈ clean|drifted|no_baseline|no_snapshots|baseline_gone.
type DriftInfo struct {
	Status  string
	Added   []DriftEntry
	Removed []DriftEntry
	Changed []DriftEntry
}

// StatusResult is the current/baseline/drift view of a config.
type StatusResult struct {
	ConfigID         string
	ConfigName       string
	ConfigStatus     string
	CurrentSnapshot  *SnapshotMeta
	BaselineSnapshot *SnapshotMeta
	Drift            *DriftInfo
}

// HistoryResult is a paged snapshot listing for the status history mode.
type HistoryResult struct {
	ConfigID   string
	Snapshots  []SnapshotMeta
	NextCursor string
}

// MergeResult reports the merge outcome — no variable values are returned.
type MergeResult struct {
	NewSnapshotHash string
	NewSeq          int64
	StrategyUsed    string
	KeysMerged      int
	KeysConflicted  int
	CreatedAt       time.Time
	DryRun          bool
}

// DeleteResult confirms a soft-delete.
type DeleteResult struct {
	ConfigID           string
	DeletedAt          time.Time
	SnapshotsPreserved string
}

// BaselineResult reports the baseline transition.
type BaselineResult struct {
	ConfigID        string
	NewBaselineHash *string
	OldBaselineHash *string
	UpdatedAt       time.Time
}
