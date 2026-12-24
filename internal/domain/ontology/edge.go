package ontology

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

// EndpointKind identifies the layer or store an ontology edge endpoint belongs to.
type EndpointKind string

const (
	EndpointOntology   EndpointKind = "ontology"
	EndpointCodeEntity EndpointKind = "code_entity"
	EndpointICGEntity  EndpointKind = "icg_entity"
	EndpointKanbanEpic EndpointKind = "kanban_epic"
	EndpointKanbanCard EndpointKind = "kanban_card"
	EndpointCardTask   EndpointKind = "cardtask"
	EndpointVaultDoc   EndpointKind = "vault_doc"
	EndpointTLASpec    EndpointKind = "tla_spec"
)

// Valid reports whether e is a known EndpointKind.
func (e EndpointKind) Valid() bool {
	switch e {
	case EndpointOntology, EndpointCodeEntity, EndpointICGEntity,
		EndpointKanbanEpic, EndpointKanbanCard, EndpointCardTask,
		EndpointVaultDoc, EndpointTLASpec:
		return true
	default:
		return false
	}
}

// RelationKind classifies the semantic meaning of a directed edge.
type RelationKind string

const (
	RelMotivatedBy     RelationKind = "motivated_by"
	RelDecomposesInto  RelationKind = "decomposes_into"
	RelProtects        RelationKind = "protects"
	RelMitigates       RelationKind = "mitigates"
	RelConflictsWith   RelationKind = "conflicts_with"
	RelConstrains      RelationKind = "constrains"
	RelSupersedes      RelationKind = "supersedes"
	RelResolves        RelationKind = "resolves"
	RelRealizedBy      RelationKind = "realized_by"
	RelEnforcedBy      RelationKind = "enforced_by"
	RelVerifiedBy      RelationKind = "verified_by"
	RelGovernedBy      RelationKind = "governed_by"
	RelAddresses       RelationKind = "addresses"
	RelDeployedOn      RelationKind = "deployed_on"
	RelReadsDatastore  RelationKind = "reads_datastore"
	RelReadsSecret     RelationKind = "reads_secret"
	RelExposesEndpoint RelationKind = "exposes_endpoint"
)

// Valid reports whether r is a known RelationKind.
func (r RelationKind) Valid() bool {
	switch r {
	case RelMotivatedBy, RelDecomposesInto, RelProtects, RelMitigates,
		RelConflictsWith, RelConstrains, RelSupersedes, RelResolves,
		RelRealizedBy, RelEnforcedBy, RelVerifiedBy, RelGovernedBy,
		RelAddresses, RelDeployedOn, RelReadsDatastore, RelReadsSecret,
		RelExposesEndpoint:
		return true
	default:
		return false
	}
}

// Provenance identifies how an ontology edge was established.
type Provenance string

const (
	ProvenanceAuthored     Provenance = "authored"
	ProvenanceExtractedAST Provenance = "extracted_ast"
	ProvenanceExtractedSDD Provenance = "extracted_sdd"
	ProvenanceVerifiedTest Provenance = "verified_test"
	ProvenanceVerifiedTLA  Provenance = "verified_tla"
	ProvenanceInferredLLM  Provenance = "inferred_llm"
)

// Valid reports whether p is a known Provenance value.
func (p Provenance) Valid() bool {
	switch p {
	case ProvenanceAuthored, ProvenanceExtractedAST, ProvenanceExtractedSDD,
		ProvenanceVerifiedTest, ProvenanceVerifiedTLA, ProvenanceInferredLLM:
		return true
	default:
		return false
	}
}

// OntologyEdge is a directed, typed link between two ontological or artifact endpoints.
type OntologyEdge struct {
	ID          string            `json:"id"`
	WorkspaceID string            `json:"workspace_id"`
	FromKind    EndpointKind      `json:"from_kind"`
	FromID      string            `json:"from_id"`
	ToKind      EndpointKind      `json:"to_kind"`
	ToID        string            `json:"to_id"`
	Kind        RelationKind      `json:"kind"`
	Status      LifecycleStatus   `json:"status"`
	Provenance  Provenance        `json:"provenance"`
	Confidence  float32           `json:"confidence"`
	EvidenceRef string            `json:"evidence_ref,omitempty"`
	TargetHash  string            `json:"target_hash,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

// NewOntologyEdge constructs a validated OntologyEdge. When id is empty, a
// deterministic ID is derived from the canonical edge tuple. Confidence is clamped to [0, 1].
func NewOntologyEdge(
	id, workspaceID string,
	fromKind EndpointKind, fromID string,
	toKind EndpointKind, toID string,
	kind RelationKind,
	status LifecycleStatus,
	provenance Provenance,
	confidence float32,
	evidenceRef, targetHash string,
	metadata map[string]string,
	now time.Time,
) (OntologyEdge, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	fromID = strings.TrimSpace(fromID)
	toID = strings.TrimSpace(toID)
	id = strings.TrimSpace(id)
	if workspaceID == "" {
		return OntologyEdge{}, ErrEmptyWorkspace
	}
	if !fromKind.Valid() || !toKind.Valid() {
		return OntologyEdge{}, ErrInvalidEndpointKind
	}
	if fromID == "" || toID == "" {
		return OntologyEdge{}, ErrEmptyID
	}
	if fromKind == toKind && fromID == toID {
		return OntologyEdge{}, ErrSelfEdge
	}
	if !kind.Valid() {
		return OntologyEdge{}, ErrInvalidEdgeKind
	}
	if status == "" {
		status = StatusPlanned
	}
	if !status.Valid() {
		return OntologyEdge{}, ErrInvalidStatus
	}
	if provenance == "" {
		provenance = ProvenanceAuthored
	}
	if !provenance.Valid() {
		return OntologyEdge{}, ErrInvalidProvenance
	}
	if confidence < 0 {
		confidence = 0
	} else if confidence > 1 {
		confidence = 1
	}
	if id == "" {
		id = CanonicalEdgeID(fromKind, fromID, toKind, toID, kind)
	}

	return OntologyEdge{
		ID:          id,
		WorkspaceID: workspaceID,
		FromKind:    fromKind,
		FromID:      fromID,
		ToKind:      toKind,
		ToID:        toID,
		Kind:        kind,
		Status:      status,
		Provenance:  provenance,
		Confidence:  confidence,
		EvidenceRef: strings.TrimSpace(evidenceRef),
		TargetHash:  strings.TrimSpace(targetHash),
		Metadata:    copyStringMap(metadata),
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
}

// CanonicalEdgeID produces a deterministic identifier for a unique edge tuple.
func CanonicalEdgeID(fromKind EndpointKind, fromID string, toKind EndpointKind, toID string, kind RelationKind) string {
	raw := string(fromKind) + ":" + fromID + "|" + string(kind) + "|" + string(toKind) + ":" + toID
	sum := sha256.Sum256([]byte(raw))
	return "edge-" + hex.EncodeToString(sum[:])[:16]
}
