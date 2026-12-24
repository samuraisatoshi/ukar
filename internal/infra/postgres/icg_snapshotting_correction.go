package postgres

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

var _ icg.CorrectionStore = (*SnapshottingCorrectionStore)(nil)

// SnapshottingCorrectionStore marks every env a correction touched dirty; an edge belongs
// to its source entity's env, so that can differ from the target entity's.
type SnapshottingCorrectionStore struct {
	inner   icg.CorrectionStore
	reader  icg.Store
	tracker *SnapshotDirtyTracker
}

func NewSnapshottingCorrectionStore(inner icg.CorrectionStore, reader icg.Store, tracker *SnapshotDirtyTracker) *SnapshottingCorrectionStore {
	return &SnapshottingCorrectionStore{inner: inner, reader: reader, tracker: tracker}
}

func (s *SnapshottingCorrectionStore) DeleteEdge(ctx context.Context, workspaceID, edgeID string) (icg.Edge, error) {
	edge, err := s.inner.DeleteEdge(ctx, workspaceID, edgeID)
	if err != nil {
		return edge, err
	}
	s.markEntityEnv(ctx, workspaceID, edge.FromID)
	return edge, nil
}

func (s *SnapshottingCorrectionStore) RemoveEntity(ctx context.Context, workspaceID, entityID string, cascade bool) (icg.RemovalReport, error) {
	report, err := s.inner.RemoveEntity(ctx, workspaceID, entityID, cascade)
	if err != nil {
		return report, err
	}
	s.tracker.MarkEnv(workspaceID, report.Entity.Env)
	for _, e := range report.Edges {
		if e.FromID != entityID {
			s.markEntityEnv(ctx, workspaceID, e.FromID)
		}
	}
	for _, childID := range report.Children {
		s.markEntityEnv(ctx, workspaceID, childID)
	}
	return report, nil
}

func (s *SnapshottingCorrectionStore) ReplaceEntity(ctx context.Context, workspaceID, oldID string, next icg.Entity) (icg.ReplacementReport, error) {
	report, err := s.inner.ReplaceEntity(ctx, workspaceID, oldID, next)
	if err != nil {
		return report, err
	}
	s.tracker.MarkEnv(workspaceID, report.New.Env)
	for _, m := range report.Edges {
		s.markEntityEnv(ctx, workspaceID, m.After.FromID)
	}
	for _, childID := range report.Children {
		s.markEntityEnv(ctx, workspaceID, childID)
	}
	return report, nil
}

// markEntityEnv dirties the env of an entity that still exists; a lookup
// failure only skips that one mark, it never fails the correction.
func (s *SnapshottingCorrectionStore) markEntityEnv(ctx context.Context, workspaceID, entityID string) {
	if ent, err := s.reader.GetEntity(ctx, workspaceID, entityID); err == nil {
		s.tracker.MarkEnv(workspaceID, ent.Env)
	}
}
