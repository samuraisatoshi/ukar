package cardtask

import (
	"context"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

// OntologyEmitter publishes planned ontology edges linking a CardTask to its
// governing rules, invariants, capability, and problems. Implementations must fail open.
type OntologyEmitter interface {
	EmitTaskOntology(ctx context.Context, workspaceID string, task domain.CardTask)
}
