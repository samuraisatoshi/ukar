package ontology

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"
)

// NodeKind classifies an ontological concept in the domain graph.
type NodeKind string

const (
	NodeObjective    NodeKind = "objective"
	NodeProblem      NodeKind = "problem"
	NodeCapability   NodeKind = "capability"
	NodeBusinessRule NodeKind = "business_rule"
	NodeInvariant    NodeKind = "invariant"
	NodeDecision     NodeKind = "decision"
	NodeConstraint   NodeKind = "constraint"
)

// Valid reports whether k is a known NodeKind.
func (k NodeKind) Valid() bool {
	switch k {
	case NodeObjective, NodeProblem, NodeCapability, NodeBusinessRule,
		NodeInvariant, NodeDecision, NodeConstraint:
		return true
	default:
		return false
	}
}

// LifecycleStatus tracks where an ontological node or edge sits in the verification loop.
type LifecycleStatus string

const (
	StatusPlanned     LifecycleStatus = "planned"
	StatusProposed    LifecycleStatus = "proposed"
	StatusImplemented LifecycleStatus = "implemented"
	StatusVerified    LifecycleStatus = "verified"
	StatusDrifted     LifecycleStatus = "drifted"
	StatusDeprecated  LifecycleStatus = "deprecated"
)

// Valid reports whether s is a known LifecycleStatus.
func (s LifecycleStatus) Valid() bool {
	switch s {
	case StatusPlanned, StatusProposed, StatusImplemented, StatusVerified, StatusDrifted, StatusDeprecated:
		return true
	default:
		return false
	}
}

// Criticality ranks the business or safety impact of a node.
type Criticality string

const (
	CriticalityLow      Criticality = "low"
	CriticalityMedium   Criticality = "medium"
	CriticalityHigh     Criticality = "high"
	CriticalityCritical Criticality = "critical"
)

// Valid reports whether c is a known Criticality level.
func (c Criticality) Valid() bool {
	switch c {
	case CriticalityLow, CriticalityMedium, CriticalityHigh, CriticalityCritical:
		return true
	default:
		return false
	}
}

// OntologyNode is an intent, semantic, or governance entity scoped to a workspace.
type OntologyNode struct {
	ID          string            `json:"id"`
	WorkspaceID string            `json:"workspace_id"`
	Kind        NodeKind          `json:"kind"`
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	Status      LifecycleStatus   `json:"status"`
	Criticality Criticality       `json:"criticality"`
	Owner       string            `json:"owner,omitempty"`
	ContentHash string            `json:"content_hash"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

// NewOntologyNode constructs a validated OntologyNode with defensive metadata copy
// and a deterministic ContentHash. Defaults: status="planned", criticality="medium".
func NewOntologyNode(
	id, workspaceID string,
	kind NodeKind,
	title, description string,
	status LifecycleStatus,
	criticality Criticality,
	owner string,
	metadata map[string]string,
	now time.Time,
) (OntologyNode, error) {
	id = strings.TrimSpace(id)
	workspaceID = strings.TrimSpace(workspaceID)
	title = strings.TrimSpace(title)
	if id == "" {
		return OntologyNode{}, ErrEmptyID
	}
	if workspaceID == "" {
		return OntologyNode{}, ErrEmptyWorkspace
	}
	if !kind.Valid() {
		return OntologyNode{}, ErrInvalidNodeKind
	}
	if title == "" {
		return OntologyNode{}, ErrEmptyTitle
	}
	if status == "" {
		status = StatusPlanned
	}
	if !status.Valid() {
		return OntologyNode{}, ErrInvalidStatus
	}
	if criticality == "" {
		criticality = CriticalityMedium
	}
	if !criticality.Valid() {
		return OntologyNode{}, ErrInvalidCriticality
	}

	meta := copyStringMap(metadata)
	n := OntologyNode{
		ID:          id,
		WorkspaceID: workspaceID,
		Kind:        kind,
		Title:       title,
		Description: strings.TrimSpace(description),
		Status:      status,
		Criticality: criticality,
		Owner:       strings.TrimSpace(owner),
		Metadata:    meta,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	n.ContentHash = ComputeNodeHash(n)
	return n, nil
}

// ComputeNodeHash returns a deterministic SHA-256 hex fingerprint of the semantic fields of n.
func ComputeNodeHash(n OntologyNode) string {
	var b strings.Builder
	b.WriteString(string(n.Kind))
	b.WriteByte('|')
	b.WriteString(n.Title)
	b.WriteByte('|')
	b.WriteString(n.Description)
	b.WriteByte('|')
	b.WriteString(string(n.Criticality))
	b.WriteByte('|')
	b.WriteString(n.Owner)
	if len(n.Metadata) > 0 {
		keys := make([]string, 0, len(n.Metadata))
		for k := range n.Metadata {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteByte('|')
			b.WriteString(k)
			b.WriteByte('=')
			b.WriteString(n.Metadata[k])
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func copyStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
