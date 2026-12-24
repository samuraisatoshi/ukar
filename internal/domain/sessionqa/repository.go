package sessionqa

import "context"

// QARepository is the persistence port for session Q&A items.
// Implementations must live in infra — never import infra from this package.
type QARepository interface {
	// Save persists a new QAItem and returns it with the assigned ID.
	Save(ctx context.Context, item QAItem) (QAItem, error)

	// Update replaces mutable fields (answer, decision, status, answeredBy,
	// decidedBy, fileRefs, updatedAt) on an existing item.
	Update(ctx context.Context, item QAItem) (QAItem, error)

	// GetByEntryID returns the QAItem identified by channel + entryID.
	GetByEntryID(ctx context.Context, channel, entryID string) (QAItem, error)

	// List returns items in a channel ordered by created_at asc.
	// Pass an empty status to return all statuses.
	List(ctx context.Context, channel, status string) ([]QAItem, error)

	// CountByChannel returns the total number of items in a channel.
	CountByChannel(ctx context.Context, channel string) (int64, error)
}
