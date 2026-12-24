package cardtask

import (
	"context"
	"fmt"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

// DeliveryReader gives the deliveries that the spec doc of a card lists, in the order of the doc (CD-GROOMING-DET-DELIVERY-DECOMPOSE).
// The infra adapter implements it. When the doc gives no usable list, the error wraps domain.ErrNoDeliveries.
type DeliveryReader interface {
	Deliveries(ctx context.Context, scopeDoc string) ([]string, error)
}

// WithDeliveries turns on the split by deliveries: a call with no units makes one task for each delivery of the doc,
// and it never falls back to the criteria. A call with units works as before. Without this option the tasks come from
// the criteria, as before. The caller turns it on only under card policy v2.
func (s *DecomposeService) WithDeliveries(r DeliveryReader) *DecomposeService {
	s.deliveries = r
	return s
}

// readDeliveries reads the deliveries of the card. An empty list with no error is the same fault as an error: the card
// would get no task.
func (s *DecomposeService) readDeliveries(ctx context.Context, card CardSummary) ([]string, error) {
	deliveries, err := s.deliveries.Deliveries(ctx, card.ScopeDoc)
	if err != nil {
		return nil, fmt.Errorf("cardtask.decompose: card %s: %w", card.ID, err)
	}
	if len(deliveries) == 0 {
		return nil, fmt.Errorf("cardtask.decompose: card %s: %w: the list is empty", card.ID, domain.ErrNoDeliveries)
	}
	return deliveries, nil
}

// deliveryUnits makes one unit for each delivery. The name is the card id, the word Delivery and the position with two
// digits, for example CD-X.Delivery02. A unit has no SatisfiesCriteria: a card that needs it gets the old error, and the
// caller gives the units.
func deliveryUnits(cardID string, n int) []UnitHint {
	units := make([]UnitHint, 0, n)
	for i := 0; i < n; i++ {
		units = append(units, UnitHint{Type: domain.UnitClass, Name: fmt.Sprintf("%s.Delivery%02d", cardID, i+1)})
	}
	return units
}
