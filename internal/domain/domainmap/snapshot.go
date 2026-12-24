package domainmap

import "time"

// Snapshot captures a point-in-time summary of the entities and relations in a
// workspace. It is produced by the application layer after an extraction run
// and serves as a lightweight record of what was analysed and when.
//
// Domain rule: the domain type carries CreatedAt as a plain field but NEVER
// calls time.Now(). The timestamp is always supplied by the application layer
// (e.g. the use-case or command handler) that creates the Snapshot value before
// persisting it.
type Snapshot struct {
	// ID is the unique identifier of this snapshot record (e.g. a UUID).
	ID string `json:"id"`

	// WorkspaceID scopes this snapshot to a specific analysis workspace.
	WorkspaceID string `json:"workspace_id"`

	// EntityCount is the number of CodeEntity records captured in this run.
	EntityCount int `json:"entity_count"`

	// RelationCount is the number of Relation records captured in this run.
	RelationCount int `json:"relation_count"`

	// CountOnly is true when the snapshot records only counts and does not
	// include the full entity/relation payloads. Useful for large workspaces
	// where storing full payloads would exceed the snapshot size limit.
	CountOnly bool `json:"count_only"`

	// CreatedAt is the wall-clock time at which the snapshot was taken.
	// It is set by the application layer — never by the domain itself.
	CreatedAt time.Time `json:"created_at"`
}
