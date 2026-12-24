package kbhttp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// docDeliveries gives the deliveries of the vault doc of a card to cardtask.decompose (CD-GROOMING-DET-DELIVERY-DECOMPOSE).
// It implements ctapp.DeliveryReader over the doc port that grooming-validate uses. A doc that gives no usable list
// is an error that wraps domain.ErrNoDeliveries, so the handler answers 422 with the reason. The reader has no
// fallback: it never takes the criteria of the card in place of the doc.
type docDeliveries struct {
	docs kbapp.DocTextReader
}

// errNoDocReader is a fault of the server, not of the caller: the vault is not available. It does not wrap
// domain.ErrNoDeliveries, so it answers 500.
var errNoDocReader = errors.New("cardtask.decompose: the vault is not available, so the doc of the card cannot be read")

// Deliveries reads the doc at scopeDoc once and returns its deliveries, in the order of the doc.
func (d docDeliveries) Deliveries(ctx context.Context, scopeDoc string) ([]string, error) {
	if d.docs == nil {
		return nil, errNoDocReader
	}
	ref := strings.TrimSpace(scopeDoc)
	if !kanban.DocRefApplies(ref) {
		return nil, fmt.Errorf("%w: the card has no vault doc (scope_doc is %q): link the spec doc to the card", domain.ErrNoDeliveries, ref)
	}
	text, found, err := d.docs.ReadDocText(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("%w: the doc %s cannot be read: %w", domain.ErrNoDeliveries, ref, err)
	}
	if !found {
		return nil, fmt.Errorf("%w: the doc %s does not exist", domain.ErrNoDeliveries, ref)
	}
	items := kanban.DocDeliveries(text)
	switch n := len(items); {
	case n == 0:
		return nil, fmt.Errorf("%w: the doc %s has no numbered item in the section Deliveries", domain.ErrNoDeliveries, ref)
	case n > kanban.DocMaxDeliveries:
		return nil, fmt.Errorf("%w: the doc %s lists %d deliveries, over the limit of %d: split the card into an epic", domain.ErrNoDeliveries, ref, n, kanban.DocMaxDeliveries)
	}
	return items, nil
}
