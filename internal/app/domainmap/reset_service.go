package dmapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ResetService removes all extracted entities and relations for a workspace,
// allowing a clean re-extraction run, and purges the ghost vectors they leave behind
// (12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md). Idempotent: a workspace without data
// succeeds silently.
//
// Layering: imports domain ports only (DIP). Logic lives here, not in the HTTP handler.
type ResetService struct {
	entityWriter   domainmap.EntityWriter
	relationWriter domainmap.RelationWriter
	purger         domainmap.VectorPurger
}

// NewResetService constructs a ResetService. Both writers are required.
func NewResetService(ew domainmap.EntityWriter, rw domainmap.RelationWriter) *ResetService {
	return &ResetService{entityWriter: ew, relationWriter: rw}
}

// SetVectorPurger wires the optional ghost-vector purge that follows the removal.
func (s *ResetService) SetVectorPurger(p domainmap.VectorPurger) { s.purger = p }

// Reset deletes all relations, then all entities, of workspaceID, then purges the ghost
// vectors when a purger is wired. A purge failure wraps domainmap.ErrVectorPurgeFailed:
// the entities are already gone and the purge can be re-run on its own.
func (s *ResetService) Reset(ctx context.Context, workspaceID string) (domainmap.VectorPurgeReport, error) {
	report := domainmap.VectorPurgeReport{WorkspaceID: workspaceID}
	if err := s.relationWriter.DeleteAll(ctx, workspaceID); err != nil {
		return report, fmt.Errorf("reset_service: delete relations ws=%q: %w", workspaceID, err)
	}
	if err := s.entityWriter.DeleteAll(ctx, workspaceID); err != nil {
		return report, fmt.Errorf("reset_service: delete entities ws=%q: %w", workspaceID, err)
	}
	if s.purger == nil {
		return report, nil
	}
	purged, err := s.purger.PurgeGhostVectors(ctx, workspaceID, true)
	if err != nil {
		return purged, fmt.Errorf("reset_service: ws=%q: %w: %w", workspaceID, domainmap.ErrVectorPurgeFailed, err)
	}
	return purged, nil
}
