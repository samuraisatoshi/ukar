package usermodel

import "context"

// Store is the domain port for usermodel persistence. It is deliberately
// small: Append is the only way to create a row, Supersede is the only way
// to mutate one (and only ever flips Superseded/SupersedesID), and there is
// no Delete — the append-only invariant is enforced by the shape of this
// interface, not by convention alone.
type Store interface {
	// Append persists a new Observation and returns it with ID/CreatedAt
	// populated when the caller left them zero. It never mutates or
	// removes any existing row.
	Append(ctx context.Context, o Observation) (Observation, error)

	// ListActive returns every non-superseded Observation in the exact
	// (workspaceID, topic) partition, in no particular guaranteed order.
	// workspaceID == "" selects the global partition; it is never mixed
	// with a specific workspace's rows, and two different non-empty
	// workspaceIDs never see each other's rows.
	ListActive(ctx context.Context, workspaceID, topic string) ([]Observation, error)

	// Supersede marks the Observation identified by id as superseded by
	// winnerID: it sets Superseded=true and SupersedesID=winnerID and
	// touches no other column. It is the only mutation this port allows.
	Supersede(ctx context.Context, id, winnerID string) error

	// ListHistory returns EVERY Observation ever recorded in the exact
	// (workspaceID, topic) partition — active and superseded alike — ordered
	// oldest first, so the full supersede lineage reads as a timeline. This
	// is the audit-trail view; ListActive is the current-state view.
	ListHistory(ctx context.Context, workspaceID, topic string) ([]Observation, error)

	// WithTopicLock runs fn with exclusive access to the (workspaceID,
	// topic) partition, serializing concurrent Reconcile calls for the
	// same partition so two racing Reconcile runs can never pick two
	// different winners for the same topic. Implementations backed by a
	// real database are expected to take a `SELECT ... FOR UPDATE` lock
	// over every active row in the partition for the duration of fn (the
	// same idiom as icg.Store.RunInSnapshotTx, adapted for a write lock
	// instead of a read snapshot); an in-memory fake may serialize with a
	// plain per-partition mutex. fn must do all of its reads/writes
	// through the txStore it is given, not through the outer Store, so
	// everything happens inside the lock.
	WithTopicLock(ctx context.Context, workspaceID, topic string, fn func(ctx context.Context, txStore Store) error) error
}
