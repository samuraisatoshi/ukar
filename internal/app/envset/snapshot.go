package envset

import (
	"context"
	"errors"
	"strconv"

	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
)

// Snapshot appends a content-addressed snapshot of cmd.Vars to a config.
// Identical content is idempotent: the existing snapshot is returned with
// AlreadyExisted. The response carries metadata only — never variable values.
func (s *Service) Snapshot(ctx context.Context, cmd SnapshotCommand) (SnapshotResult, error) {
	if cmd.WorkspaceID == "" {
		return SnapshotResult{}, invalidErr("workspace_id is required")
	}
	if cmd.ConfigID == "" {
		return SnapshotResult{}, invalidErr("config_id is required")
	}
	if len(cmd.Vars) > maxSnapshotVars {
		return SnapshotResult{}, invalidErr("vars exceeds 1000 key limit")
	}

	configID := envsnap.EnvConfigID(cmd.ConfigID)
	if _, err := s.configs.FindByID(ctx, configID, cmd.WorkspaceID); isNotFound(err) {
		return SnapshotResult{}, notFoundErr("env config not found")
	} else if err != nil {
		return SnapshotResult{}, internalErr(err)
	}

	entries := make([]envsnap.EnvEntry, 0, len(cmd.Vars))
	for k, v := range cmd.Vars {
		e, err := envsnap.NewEnvEntry(envsnap.EnvKey(k), v, envsnap.IsSensitiveKey(k))
		if err != nil {
			return SnapshotResult{}, invalidErr("invalid key " + k + ": " + err.Error())
		}
		entries = append(entries, e)
	}

	hash, err := s.hasher.CanonicalHash(entries)
	if err != nil {
		return SnapshotResult{}, internalErr(err)
	}

	snap, domErr := envsnap.NewEnvSnapshot(hash, configID, entries, s.clock)
	if domErr != nil {
		return SnapshotResult{}, domainInvalid(domErr)
	}

	seq, appendErr := s.snapshots.Append(ctx, snap)
	if errors.Is(appendErr, envsnap.ErrSnapshotAlreadyExists) {
		existing, fetchErr := s.snapshots.FindByHash(ctx, hash, configID)
		if fetchErr != nil {
			return SnapshotResult{}, internalErr(fetchErr)
		}
		return SnapshotResult{
			SnapshotHash:   string(hash),
			Seq:            existing.Seq(),
			KeyCount:       existing.EntryCount(),
			CreatedAt:      existing.CreatedAt(),
			AlreadyExisted: true,
		}, nil
	}
	if appendErr != nil {
		return SnapshotResult{}, internalErr(appendErr)
	}

	return SnapshotResult{
		SnapshotHash: string(hash),
		Seq:          seq,
		KeyCount:     len(entries),
		CreatedAt:    snap.CreatedAt(),
	}, nil
}

// Get returns a single snapshot's variables with sensitive values masked to
// "***" (AC#5 — raw secret values are never surfaced).
func (s *Service) Get(ctx context.Context, q GetQuery) (GetResult, error) {
	if q.WorkspaceID == "" {
		return GetResult{}, invalidErr("workspace_id is required")
	}
	if q.ConfigID == "" {
		return GetResult{}, invalidErr("config_id is required")
	}
	if q.SnapshotHash == "" {
		return GetResult{}, invalidErr("snapshot_hash is required")
	}

	configID := envsnap.EnvConfigID(q.ConfigID)
	if _, err := s.configs.FindByID(ctx, configID, q.WorkspaceID); isNotFound(err) {
		return GetResult{}, notFoundErr("env config not found")
	} else if err != nil {
		return GetResult{}, internalErr(err)
	}

	snap, err := s.snapshots.FindByHash(ctx, envsnap.SnapshotHash(q.SnapshotHash), configID)
	if isSnapshotNotFound(err) {
		return GetResult{}, notFoundErr("snapshot not found")
	}
	if err != nil {
		return GetResult{}, internalErr(err)
	}

	vars := make(map[string]string, snap.EntryCount())
	for _, e := range snap.Entries() {
		vars[string(e.Key())] = e.Masked()
	}
	return GetResult{
		SnapshotHash: string(snap.Hash()),
		Seq:          snap.Seq(),
		CreatedAt:    snap.CreatedAt(),
		Vars:         vars,
		KeyCount:     snap.EntryCount(),
	}, nil
}

// List pages a config's snapshot history (metadata only). A config absent in
// the given workspace yields an empty page rather than an error (read scoping).
func (s *Service) List(ctx context.Context, q ListQuery) (ListResult, error) {
	if q.WorkspaceID == "" {
		return ListResult{}, invalidErr("workspace_id is required")
	}
	if q.ConfigID == "" {
		return ListResult{}, invalidErr("config_id is required")
	}

	configID := envsnap.EnvConfigID(q.ConfigID)
	cfg, err := s.configs.FindByID(ctx, configID, q.WorkspaceID)
	if isNotFound(err) {
		return ListResult{Snapshots: []SnapshotMeta{}}, nil
	}
	if err != nil {
		return ListResult{}, internalErr(err)
	}

	cursor, curErr := parseCursor(q.Cursor)
	if curErr != nil {
		return ListResult{}, curErr
	}

	snaps, next, listErr := s.snapshots.ListByConfig(ctx, configID, clampLimit(q.Limit), cursor)
	if listErr != nil {
		return ListResult{}, internalErr(listErr)
	}

	baseline := cfg.BaselineSnapshotID()
	items := make([]SnapshotMeta, 0, len(snaps))
	for _, snap := range snaps {
		items = append(items, toMeta(snap, baseline))
	}
	res := ListResult{Snapshots: items}
	if next != nil {
		res.NextCursor = strconv.FormatInt(next.Seq, 10)
	}
	return res, nil
}

// parseCursor decodes an opaque seq cursor; empty means "from newest".
func parseCursor(cursor string) (*envsnap.SnapshotCursor, error) {
	if cursor == "" {
		return nil, nil
	}
	seq, err := strconv.ParseInt(cursor, 10, 64)
	if err != nil {
		return nil, invalidErr("invalid cursor")
	}
	return &envsnap.SnapshotCursor{Seq: seq}, nil
}
