package agentcontext

import (
	"context"
	"fmt"

	domain "github.com/samuraisatoshi/ukar/internal/domain/agentcontext"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// LedgerService implements the CD-CARD-ARTIFACT-LEDGER use cases: explicit
// recording of files produced/touched by a card, and lookups by card/epic.
type LedgerService struct {
	repo  domain.ArtifactRepository
	cards kanban.CardReader
	clock Clock
}

// NewLedgerService wires a LedgerService. cards resolves a card's current
// EpicID live on every Record call — same pattern as ProfileService.Resolve,
// never cached in the ledger.
func NewLedgerService(repo domain.ArtifactRepository, cards kanban.CardReader, clock Clock) *LedgerService {
	return &LedgerService{repo: repo, cards: cards, clock: clock}
}

// Record traces filePaths against cardID, resolving the card's current
// EpicID live via kanban.CardReader.
func (s *LedgerService) Record(ctx context.Context, cardID string, filePaths []string) error {
	card, err := s.cards.GetCard(ctx, cardID)
	if err != nil {
		return fmt.Errorf("agentcontext: record artifacts for card %q: %w", cardID, err)
	}
	return s.repo.RecordArtifacts(ctx, cardID, card.EpicID, filePaths, s.clock.Now())
}

// ListByCard returns every file path recorded for cardID.
func (s *LedgerService) ListByCard(ctx context.Context, cardID string) ([]string, error) {
	return s.repo.ListByCard(ctx, cardID)
}

// ListByEpic returns every file path recorded for any card under epicID.
func (s *LedgerService) ListByEpic(ctx context.Context, epicID string) ([]string, error) {
	return s.repo.ListByEpic(ctx, epicID)
}
