package envset

import (
	"context"
	"strconv"

	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
)

// Status returns the current snapshot, baseline snapshot and drift verdict for
// a config. Drift is computed by the domain DetectDrift (values pre-masked).
func (s *Service) Status(ctx context.Context, q StatusQuery) (StatusResult, error) {
	if q.WorkspaceID == "" {
		return StatusResult{}, invalidErr("workspace_id is required")
	}
	if q.ConfigID == "" {
		return StatusResult{}, invalidErr("config_id is required")
	}

	cfg, err := s.configs.FindByID(ctx, envsnap.EnvConfigID(q.ConfigID), q.WorkspaceID)
	if isNotFound(err) {
		return StatusResult{}, notFoundErr("env config not found")
	}
	if err != nil {
		return StatusResult{}, internalErr(err)
	}

	res := StatusResult{
		ConfigID:     string(cfg.ID()),
		ConfigName:   cfg.Name(),
		ConfigStatus: string(cfg.Status()),
	}

	current, err := s.snapshots.FindLatest(ctx, cfg.ID())
	if isSnapshotNotFound(err) {
		res.Drift = &DriftInfo{Status: "no_snapshots"}
		return res, nil
	}
	if err != nil {
		return StatusResult{}, internalErr(err)
	}
	currentMeta := toMeta(current, cfg.BaselineSnapshotID())
	res.CurrentSnapshot = &currentMeta

	baselinePtr := cfg.BaselineSnapshotID()
	if baselinePtr == nil {
		res.Drift = &DriftInfo{Status: "no_baseline"}
		return res, nil
	}

	baseline, bErr := s.snapshots.FindByHash(ctx, *baselinePtr, cfg.ID())
	if isSnapshotNotFound(bErr) {
		res.Drift = &DriftInfo{Status: "baseline_gone"}
		return res, nil
	}
	if bErr != nil {
		return StatusResult{}, internalErr(bErr)
	}
	baselineMeta := toMeta(baseline, baselinePtr)
	res.BaselineSnapshot = &baselineMeta

	report := envsnap.DetectDrift(baseline.Hash(), current.Hash(), baseline.Entries(), current.Entries())
	res.Drift = buildDriftInfo(report)
	return res, nil
}

// History pages a config's snapshot history (metadata only).
func (s *Service) History(ctx context.Context, q HistoryQuery) (HistoryResult, error) {
	if q.WorkspaceID == "" {
		return HistoryResult{}, invalidErr("workspace_id is required")
	}
	if q.ConfigID == "" {
		return HistoryResult{}, invalidErr("config_id is required")
	}

	cfg, err := s.configs.FindByID(ctx, envsnap.EnvConfigID(q.ConfigID), q.WorkspaceID)
	if isNotFound(err) {
		return HistoryResult{}, notFoundErr("env config not found")
	}
	if err != nil {
		return HistoryResult{}, internalErr(err)
	}

	cursor, curErr := parseCursor(q.Cursor)
	if curErr != nil {
		return HistoryResult{}, curErr
	}

	snaps, next, listErr := s.snapshots.ListByConfig(ctx, cfg.ID(), clampLimit(q.Limit), cursor)
	if listErr != nil {
		return HistoryResult{}, internalErr(listErr)
	}

	baseline := cfg.BaselineSnapshotID()
	items := make([]SnapshotMeta, 0, len(snaps))
	for _, snap := range snaps {
		items = append(items, toMeta(snap, baseline))
	}
	res := HistoryResult{ConfigID: string(cfg.ID()), Snapshots: items}
	if next != nil {
		res.NextCursor = strconv.FormatInt(next.Seq, 10)
	}
	return res, nil
}

// ── StatusOrHistory ───────────────────────────────────────────────────────────

// StatusOrHistoryQuery unifies status and history query parameters.
type StatusOrHistoryQuery struct {
	WorkspaceID string
	ConfigID    string
	History     bool
	Limit       int
	Cursor      string
}

// StatusOrHistoryResult carries either a StatusResult or a HistoryResult.
type StatusOrHistoryResult struct {
	IsHistory bool
	Status    *StatusResult
	History   *HistoryResult
}

// StatusOrHistory dispatches to History when q.History is true, else Status.
func (s *Service) StatusOrHistory(ctx context.Context, q StatusOrHistoryQuery) (StatusOrHistoryResult, error) {
	if q.History {
		r, err := s.History(ctx, HistoryQuery{
			WorkspaceID: q.WorkspaceID,
			ConfigID:    q.ConfigID,
			Limit:       q.Limit,
			Cursor:      q.Cursor,
		})
		if err != nil {
			return StatusOrHistoryResult{}, err
		}
		return StatusOrHistoryResult{IsHistory: true, History: &r}, nil
	}
	r, err := s.Status(ctx, StatusQuery{WorkspaceID: q.WorkspaceID, ConfigID: q.ConfigID})
	if err != nil {
		return StatusOrHistoryResult{}, err
	}
	return StatusOrHistoryResult{IsHistory: false, Status: &r}, nil
}

// buildDriftInfo projects a domain DriftReport to the app DriftInfo result.
func buildDriftInfo(r envsnap.DriftReport) *DriftInfo {
	if !r.HasDrift() {
		return &DriftInfo{Status: "clean"}
	}
	info := &DriftInfo{Status: "drifted"}
	for _, e := range r.Added {
		info.Added = append(info.Added, DriftEntry{
			Key:          string(e.Key),
			CurrentValue: e.CurrentValue,
			Kind:         string(e.Kind),
		})
	}
	for _, e := range r.Removed {
		info.Removed = append(info.Removed, DriftEntry{
			Key:           string(e.Key),
			BaselineValue: e.BaselineValue,
			Kind:          string(e.Kind),
		})
	}
	for _, e := range r.Changed {
		info.Changed = append(info.Changed, DriftEntry{
			Key:           string(e.Key),
			BaselineValue: e.BaselineValue,
			CurrentValue:  e.CurrentValue,
			Kind:          string(e.Kind),
		})
	}
	return info
}
