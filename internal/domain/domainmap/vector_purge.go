package domainmap

import (
	"context"
	"errors"
)

// Ghost-vector rules: 12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md.

// EntityVectorNamespace is the embeddings namespace of domain-map vectors.
const EntityVectorNamespace = "code"

// EntityVectorIDPrefix is the id prefix shared by every entity vector of a workspace.
func EntityVectorIDPrefix(workspaceID string) string { return "emb:" + workspaceID + ":" }

// EntityVectorID is the id of the per-entity vector of (workspace, fqn).
func EntityVectorID(workspaceID, fqn string) string { return EntityVectorIDPrefix(workspaceID) + fqn }

// ErrVectorPurgeFailed marks a purge that failed after entities were already removed.
var ErrVectorPurgeFailed = errors.New("domainmap: vector purge failed")

// VectorPurgeReport counts the ghost vectors of one workspace per population.
type VectorPurgeReport struct {
	WorkspaceID string
	Applied     bool
	// EntityVectors counts per-entity vectors (id emb:<workspace>:<fqn>).
	EntityVectors int64
	// CorpusVectors counts search-corpus chunks (domain_map tagged).
	CorpusVectors int64
	// More is true when an apply stopped at its per-run cap; call again.
	More bool
}

// Total is the number of ghost vectors across both populations.
func (r VectorPurgeReport) Total() int64 { return r.EntityVectors + r.CorpusVectors }

// VectorPurger removes ghost vectors of one workspace; apply=false only counts them.
type VectorPurger interface {
	PurgeGhostVectors(ctx context.Context, workspaceID string, apply bool) (VectorPurgeReport, error)
}
