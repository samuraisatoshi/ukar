package kbapp

import (
	"context"
	"fmt"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// DDRService implements DDR use-cases: record (upsert), get, list.
type DDRService struct{ repo kanban.DDRRepo }

// NewDDRService wires a DDRService.
func NewDDRService(repo kanban.DDRRepo) *DDRService {
	return &DDRService{repo: repo}
}

// Record creates or updates a DDR (upsert by ID). UpdatedAt is always set to
// now; CreatedAt is preserved from the incoming entity or set to now if zero.
func (s *DDRService) Record(ctx context.Context, d kanban.DDR) (kanban.DDR, error) {
	if d.ID == "" {
		return kanban.DDR{}, fmt.Errorf("ddr: id is required")
	}
	if d.WorkspaceID == "" {
		return kanban.DDR{}, fmt.Errorf("ddr: workspace_id is required")
	}
	now := time.Now().UTC()
	if d.CreatedAt.IsZero() {
		d.CreatedAt = now
	}
	d.UpdatedAt = now
	if err := s.repo.Save(ctx, d); err != nil {
		return kanban.DDR{}, err
	}
	return d, nil
}

// Get returns a DDR by ID within the workspace.
func (s *DDRService) Get(ctx context.Context, id, workspaceID string) (kanban.DDR, error) {
	return s.repo.Get(ctx, id, workspaceID)
}

// List returns all DDRs for the workspace.
func (s *DDRService) List(ctx context.Context, workspaceID string) ([]kanban.DDR, error) {
	return s.repo.List(ctx, workspaceID)
}
