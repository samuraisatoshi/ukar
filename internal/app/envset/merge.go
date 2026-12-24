package envset

import (
	"context"
	"errors"

	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
)

// Merge folds a source snapshot into a target config's latest snapshot using the
// requested strategy, guarded by an optimistic seq lock. The result is appended
// as a new immutable snapshot (or previewed when DryRun). No values are returned.
func (s *Service) Merge(ctx context.Context, cmd MergeCommand) (MergeResult, error) {
	if cmd.WorkspaceID == "" {
		return MergeResult{}, invalidErr("workspace_id is required")
	}
	if cmd.TargetConfigID == "" {
		return MergeResult{}, invalidErr("target_config_id is required")
	}
	if cmd.SourceHash == "" {
		return MergeResult{}, invalidErr("source_hash is required")
	}
	if cmd.SourceConfigID == "" {
		cmd.SourceConfigID = cmd.TargetConfigID // default: same config history
	}
	strategy := envsnap.MergeStrategy(cmd.Strategy)
	if !strategy.Valid() {
		return MergeResult{}, invalidErr("strategy must be overwrite|additive|selective|deep")
	}

	cfg, cfgErr := s.configs.FindByID(ctx, envsnap.EnvConfigID(cmd.TargetConfigID), cmd.WorkspaceID)
	if isNotFound(cfgErr) {
		return MergeResult{}, notFoundErr("target env config not found")
	}
	if cfgErr != nil {
		return MergeResult{}, internalErr(cfgErr)
	}
	if cfg.IsDeleted() {
		return MergeResult{}, conflictErr("target env config is deleted")
	}

	base, baseErr := s.targetBase(ctx, cfg, cmd.ExpectedSeq)
	if baseErr != nil {
		return MergeResult{}, baseErr
	}

	source, srcErr := s.snapshots.FindByHash(ctx,
		envsnap.SnapshotHash(cmd.SourceHash), envsnap.EnvConfigID(cmd.SourceConfigID))
	if isSnapshotNotFound(srcErr) {
		return MergeResult{}, notFoundErr("source snapshot not found")
	}
	if srcErr != nil {
		return MergeResult{}, internalErr(srcErr)
	}

	resMap := make(map[envsnap.EnvKey]string, len(cmd.Resolutions))
	for k, v := range cmd.Resolutions {
		resMap[envsnap.EnvKey(k)] = v
	}

	merged, applied, mergeErr := envsnap.MergeEntries(base.Entries(), source.Entries(), strategy, resMap)
	if mergeErr != nil {
		var unresolved envsnap.ErrUnresolvedConflict
		if errors.As(mergeErr, &unresolved) {
			return MergeResult{}, unprocessableErr(mergeErr.Error())
		}
		return MergeResult{}, invalidErr(mergeErr.Error())
	}

	newHash, hashErr := s.hasher.CanonicalHash(merged)
	if hashErr != nil {
		return MergeResult{}, internalErr(hashErr)
	}
	now := s.clock.Now()
	conflicted := len(applied)

	if cmd.DryRun {
		return MergeResult{
			NewSnapshotHash: string(newHash),
			StrategyUsed:    cmd.Strategy,
			KeysMerged:      len(merged),
			KeysConflicted:  conflicted,
			CreatedAt:       now,
			DryRun:          true,
		}, nil
	}

	newSnap, snapErr := envsnap.NewEnvSnapshot(newHash, cfg.ID(), merged, s.clock)
	if snapErr != nil {
		return MergeResult{}, domainInvalid(snapErr)
	}

	newSeq, appendErr := s.snapshots.Append(ctx, newSnap)
	if errors.Is(appendErr, envsnap.ErrSnapshotAlreadyExists) {
		existing, _ := s.snapshots.FindByHash(ctx, newHash, cfg.ID())
		return MergeResult{
			NewSnapshotHash: string(newHash),
			NewSeq:          existing.Seq(),
			StrategyUsed:    cmd.Strategy,
			KeysMerged:      len(merged),
			KeysConflicted:  conflicted,
			CreatedAt:       existing.CreatedAt(),
		}, nil
	}
	if appendErr != nil {
		return MergeResult{}, internalErr(appendErr)
	}

	if len(applied) > 0 { // best-effort audit; merge result is already durable
		_ = s.resolutions.Save(ctx, newHash, applied)
	}

	return MergeResult{
		NewSnapshotHash: string(newHash),
		NewSeq:          newSeq,
		StrategyUsed:    cmd.Strategy,
		KeysMerged:      len(merged),
		KeysConflicted:  conflicted,
		CreatedAt:       now,
	}, nil
}

// targetBase fetches the target's latest snapshot enforcing the optimistic lock.
// With no snapshots yet, expectedSeq must be 0 and an empty base is synthesised.
func (s *Service) targetBase(ctx context.Context, cfg envsnap.EnvConfig, expectedSeq int64) (envsnap.EnvSnapshot, error) {
	latest, err := s.snapshots.FindLatest(ctx, cfg.ID())
	if isSnapshotNotFound(err) {
		if expectedSeq != 0 {
			return envsnap.EnvSnapshot{}, conflictErr("version_conflict: expected_seq mismatch (no snapshots exist)")
		}
		return envsnap.RehydrateEnvSnapshot("", cfg.ID(), 0, nil, s.clock.Now()), nil
	}
	if err != nil {
		return envsnap.EnvSnapshot{}, internalErr(err)
	}
	if latest.Seq() != expectedSeq {
		return envsnap.EnvSnapshot{}, conflictErr("version_conflict: expected_seq mismatch — re-fetch and retry")
	}
	return latest, nil
}
