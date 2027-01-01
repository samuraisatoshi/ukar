package ontology

import "errors"

var (
	// ErrEmptyWorkspace indicates that a required workspace identifier is missing.
	ErrEmptyWorkspace = errors.New("ontology: workspace_id is required")
	// ErrEmptyID indicates that a required node or edge identifier is missing.
	ErrEmptyID = errors.New("ontology: id is required")
	// ErrEmptyTitle indicates that an ontology node title is blank.
	ErrEmptyTitle = errors.New("ontology: title is required")
	// ErrInvalidNodeKind indicates an unrecognized NodeKind value.
	ErrInvalidNodeKind = errors.New("ontology: invalid node kind")
	// ErrInvalidEdgeKind indicates an unrecognized RelationKind value.
	ErrInvalidEdgeKind = errors.New("ontology: invalid relation kind")
	// ErrInvalidEndpointKind indicates an unrecognized EndpointKind value.
	ErrInvalidEndpointKind = errors.New("ontology: invalid endpoint kind")
	// ErrInvalidStatus indicates an unrecognized LifecycleStatus value.
	ErrInvalidStatus = errors.New("ontology: invalid lifecycle status")
	// ErrInvalidProvenance indicates an unrecognized Provenance value.
	ErrInvalidProvenance = errors.New("ontology: invalid provenance")
	// ErrInvalidCriticality indicates an unrecognized Criticality value.
	ErrInvalidCriticality = errors.New("ontology: invalid criticality")
	// ErrSelfEdge indicates an edge whose source and target are identical.
	ErrSelfEdge = errors.New("ontology: self-referential edge is not allowed")
	// ErrTBoxViolation indicates that an edge violates domain-tbox.yaml class constraints.
	ErrTBoxViolation = errors.New("ontology: edge violates TBox class rules")
	// ErrNotFound indicates that the requested node or edge does not exist.
	ErrNotFound = errors.New("ontology: not found")
	// ErrEdgeConflict indicates that updating an edge collides with an existing semantic link.
	ErrEdgeConflict = errors.New("ontology: edge conflict with existing link")
)
