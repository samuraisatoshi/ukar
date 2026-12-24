package icg

import (
	"context"
	"fmt"
	"strings"
)

// CorrectionStore holds the atomic graph-correcting writes. Design:
// obsidian-vault/12-Scope-Docs/CD-ICG-MCP-CORRECTION-SURFACE.md.
type CorrectionStore interface {
	// DeleteEdge removes one edge of the workspace and returns it as it was.
	DeleteEdge(ctx context.Context, workspaceID, edgeID string) (Edge, error)
	// RemoveEntity deletes the entity; without cascade it refuses while links remain.
	RemoveEntity(ctx context.Context, workspaceID, entityID string, cascade bool) (RemovalReport, error)
	// ReplaceEntity registers next, moves the old entity's edges and children to it, deletes the old one.
	ReplaceEntity(ctx context.Context, workspaceID, oldID string, next Entity) (ReplacementReport, error)
}

// RemovalReport lists what one entity removal took with it.
type RemovalReport struct {
	Entity   Entity   `json:"entity"`
	Edges    []Edge   `json:"edges"`
	Children []string `json:"children"`
}

// EdgeMove is one edge re-pointed during an entity replacement.
type EdgeMove struct {
	Before Edge `json:"before"`
	After  Edge `json:"after"`
}

// ReplacementReport lists what one entity replacement moved.
type ReplacementReport struct {
	Old      Entity     `json:"old"`
	New      Entity     `json:"new"`
	Edges    []EdgeMove `json:"edges"`
	Children []string   `json:"children"`
}

const maxLinkIDsShown = 20

// HasLinksError names the edges and children that block a removal without
// cascade; it matches ErrEntityHasLinks.
type HasLinksError struct {
	EntityID string
	EdgeIDs  []string
	ChildIDs []string
}

func (e *HasLinksError) Error() string {
	return fmt.Sprintf("%s: %q still has %d edge(s) [%s] and %d child entit(ies) [%s]; remove or move them first, or call again with cascade=true to remove the entity together with its edges and detach its children",
		ErrEntityHasLinks.Error(), e.EntityID, len(e.EdgeIDs), shownIDs(e.EdgeIDs), len(e.ChildIDs), shownIDs(e.ChildIDs))
}

func (e *HasLinksError) Is(target error) bool { return target == ErrEntityHasLinks }

func shownIDs(ids []string) string {
	if len(ids) <= maxLinkIDsShown {
		return strings.Join(ids, ", ")
	}
	return fmt.Sprintf("%s, and %d more", strings.Join(ids[:maxLinkIDsShown], ", "), len(ids)-maxLinkIDsShown)
}

// IDTypeSegment returns the type segment of an id shaped env:type:name; other shapes report false.
func IDTypeSegment(id string) (string, bool) {
	parts := strings.Split(id, ":")
	if len(parts) != 3 {
		return "", false
	}
	return parts[1], true
}

// WithIDTypeSegment returns id with its type segment replaced; other shapes report false.
func WithIDTypeSegment(id, typeID string) (string, bool) {
	parts := strings.Split(id, ":")
	if len(parts) != 3 {
		return "", false
	}
	parts[1] = typeID
	return strings.Join(parts, ":"), true
}
