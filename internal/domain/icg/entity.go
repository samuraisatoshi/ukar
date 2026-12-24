package icg

import (
	"encoding/json"
	"time"
)

// ComplianceStatus classifies an entity's last-evaluated compliance state.
type ComplianceStatus string

const (
	StatusUnknown      ComplianceStatus = "unknown"
	StatusCompliant    ComplianceStatus = "compliant"
	StatusWarning      ComplianceStatus = "warning"
	StatusNonCompliant ComplianceStatus = "non_compliant"
)

// EntityType is a registered kind of infrastructure resource (e.g. "bucket", "service_account").
// Types are data-driven: new GCP resource kinds can be registered without code changes.
type EntityType struct {
	ID             string          `json:"id"`
	Label          string          `json:"label"`
	ParentTypes    []string        `json:"parent_types"`
	MetadataSchema json.RawMessage `json:"metadata_schema,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

// RelationType defines the semantics of an edge between two entity kinds.
type RelationType struct {
	ID          string    `json:"id"`
	Label       string    `json:"label"`
	FromTypes   []string  `json:"from_types"`
	ToTypes     []string  `json:"to_types"`
	Cardinality string    `json:"cardinality"` // one-to-one | one-to-many | many-to-many
	CreatedAt   time.Time `json:"created_at"`
}

// Entity is a concrete infrastructure instance registered in the ICG graph.
type Entity struct {
	ID               string           `json:"id"`
	TypeID           string           `json:"type_id"`
	Env              string           `json:"env"`
	Name             string           `json:"name"`
	ParentID         string           `json:"parent_id,omitempty"`
	Metadata         json.RawMessage  `json:"metadata"`
	ComplianceStatus ComplianceStatus `json:"compliance_status"`
	// WorkspaceID isolates ownership of the entity (CD-ICG-SCHEMA-WORKSPACE-ID).
	// Nullable/optional through this phase — fail-closed enforcement (reject
	// writes/reads for a workspace that doesn't own the entity's env) lands
	// in CD-ICG-WORKSPACE-ID-MANDATORY, not here.
	WorkspaceID string    `json:"workspace_id,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Edge is a typed directed relation between two entities.
type Edge struct {
	ID           string          `json:"id"`
	FromID       string          `json:"from_id"`
	ToID         string          `json:"to_id"`
	RelationType string          `json:"relation_type"`
	Metadata     json.RawMessage `json:"metadata,omitempty"`
	// WorkspaceID mirrors the owning entities' workspace (CD-ICG-SCHEMA-WORKSPACE-ID).
	WorkspaceID string    `json:"workspace_id,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// Graph is the full snapshot of entities and edges for a given env.
type Graph struct {
	Env      string   `json:"env"`
	Entities []Entity `json:"entities"`
	Edges    []Edge   `json:"edges"`
}
