
package vaultops

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// CardReader is the port through which the engine reads the board's current
// view of a card. It is a single-method subset of kanban.CardReader
// (internal/domain/kanban/ports.go) — Interface Segregation: the engine only
// ever needs GetCard, never ListCards, so any adapter already satisfying
// kanban.CardReader (e.g. the Postgres kanban repository, wired at the
// composition root in CT-COMPRESS-2) satisfies this port too, with no
// wrapper required. vaultops never issues SQL of its own.
type CardReader interface {
	// GetCard returns the card by ID, or an error (e.g. kanban.ErrNotFound)
	// if it does not exist.
	GetCard(ctx context.Context, id string) (kanban.Card, error)
}

