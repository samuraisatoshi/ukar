package handoff

import "fmt"

// Repository persists and retrieves HandoffDocuments.
// Implementations must live in infra — this interface has zero infra imports.
type Repository interface {
	Save(doc HandoffDocument) error
	FindByID(id string) (HandoffDocument, error)
	List(sessionID string) ([]HandoffDocument, error)
	// LatestByWorkspace returns the most recent handoff for a workspace, or
	// ErrNotFound when none exists. Used by session start to surface last-session summary.
	LatestByWorkspace(workspaceID string) (HandoffDocument, error)
}

// ErrNotFound is returned by LatestByWorkspace when no document matches.
var ErrNotFound = fmt.Errorf("handoff: not found")
