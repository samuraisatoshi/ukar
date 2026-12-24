package dmapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// RichEntityContextProvider enriches a batch of workspace entities with
// docstrings, security roles, call-graph neighbors, and ontology links.
type RichEntityContextProvider interface {
	EnrichEntities(ctx context.Context, workspaceID string, entities []domainmap.CodeEntity) (map[string]domainmap.RichEntityContext, error)
}

// embeddingHashStore is an optional extension of pendingEmbeddingStore that
// persists the computed ContentHash alongside the EmbeddingID.
type embeddingHashStore interface {
	SetEmbeddingWithHash(ctx context.Context, workspaceID, fqn, embeddingID, contentHash string) error
}

// WithContextProvider wires an optional RichEntityContextProvider so
// EmbeddingWorker embeds rich semantic entity cards instead of bare kind+FQN.
func (w *EmbeddingWorker) WithContextProvider(p RichEntityContextProvider) *EmbeddingWorker {
	w.ctxProvider = p
	return w
}
