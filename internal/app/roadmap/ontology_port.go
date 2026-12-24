package roadmap

import "context"

// OntologyEmitter publishes top-level Objective and Capability ontology nodes
// from roadmap lifecycle actions. Implementations must fail open.
type OntologyEmitter interface {
	EmitReleaseObjective(ctx context.Context, workspaceID, releaseID, title, description, version, status string)
	EmitItemCapability(ctx context.Context, workspaceID, itemID, releaseID, title, description, status string)
	LinkEpicToItem(ctx context.Context, workspaceID, itemID, epicID string)
}
