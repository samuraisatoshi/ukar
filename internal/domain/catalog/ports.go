package catalog

import "context"

// Filter holds optional predicates for narrowing a catalog list query.
// Zero-valued fields are ignored (all entries match that dimension).
type Filter struct {
	Type      CatalogEntryType
	Env       CatalogEnv
	Service   string
	Lifecycle CatalogLifecycle
}

// CatalogRepo is the persistence port for CatalogEntry aggregates.
//
// ISP: ≤5 methods. Read-only callers should accept a CatalogReader
// sub-interface introduced at the application layer if needed.
type CatalogRepo interface {
	// Get returns the CatalogEntry identified by id, or ErrNotFound.
	Get(ctx context.Context, id string) (CatalogEntry, error)
	// GetByKey returns the entry for the (name, env, service) natural key, or ErrNotFound.
	GetByKey(ctx context.Context, name string, env CatalogEnv, service string) (CatalogEntry, error)
	// List returns all entries that match the non-zero fields of f.
	List(ctx context.Context, f Filter) ([]CatalogEntry, error)
	// Upsert creates or updates a CatalogEntry (idempotent on name+env+service).
	Upsert(ctx context.Context, e CatalogEntry) error
	// Delete removes the CatalogEntry identified by id, or ErrNotFound.
	Delete(ctx context.Context, id string) error
}
