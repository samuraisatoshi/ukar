package contract

import (
	"context"
	"time"
)

// ContractVersionEntry is one row in the append-only version history of a
// contract (CD-CONTRACT-A3) — the source of contract.changelog (CD-CONTRACT-D3).
// Distinct from Contract itself: a contract's current state can be derived
// from its latest entry, but the history is not a property of the aggregate,
// it's a log of every version it has passed through.
type ContractVersionEntry struct {
	ContractID  string
	Version     SemVer
	ContentHash string
	// Breaking is the author's declaration (RegistrationService, CD-CONTRACT-B1)
	// that this version is not backward-compatible with the prior one.
	Breaking  bool
	Notes     string
	CreatedAt time.Time
}

// ContractRepository defines the persistence port for the contract bounded
// context. The application layer depends on this interface; the infra layer
// supplies the Postgres implementation (CD-CONTRACT-A3).
type ContractRepository interface {
	// Save persists Contract metadata (upsert by ID) WITHOUT touching the
	// version history — for status-only transitions (e.g. stable->deprecated)
	// that carry no content/version change. OwnerWorkspaceID is immutable
	// after creation: implementations must not let Save transfer ownership.
	// Guards against version regression: an update whose version is lower
	// than the stored one must be rejected (ErrVersionRegression), never
	// silently overwritten (CD-CONTRACT-A3 review).
	Save(ctx context.Context, c Contract) error

	// SaveWithVersion atomically upserts c's current state AND appends entry
	// to the version history in a single transaction — the write path for
	// every actual content change (RegistrationService, CD-CONTRACT-B1).
	// A plain Save + RecordVersion sequence would let a crash between the two
	// calls leave current state ahead of the audit trail; this method exists
	// to close that gap. Same regression/idempotency guards as Save and
	// RecordVersion apply.
	SaveWithVersion(ctx context.Context, c Contract, entry ContractVersionEntry) error

	// Get retrieves a Contract by its ID. Returns ErrNotFound when absent.
	Get(ctx context.Context, id string) (Contract, error)

	// ListByOwner returns all Contracts owned by ownerWorkspaceID.
	ListByOwner(ctx context.Context, ownerWorkspaceID string) ([]Contract, error)

	// ListByType returns all Contracts of the given ContractType.
	ListByType(ctx context.Context, t ContractType) ([]Contract, error)

	// RecordVersion appends entry to the version history. Idempotent:
	// recording the same (ContractID, Version) pair with the SAME
	// ContentHash again is a no-op. Recording the same (ContractID, Version)
	// pair with a DIFFERENT ContentHash is an error (ErrVersionHashMismatch)
	// — a version number must never silently point to two different
	// contents (CD-CONTRACT-A3 review).
	RecordVersion(ctx context.Context, entry ContractVersionEntry) error

	// ListVersions returns the full version history for contractID, ordered
	// by version ascending (not necessarily insertion order — a changelog
	// reads by version, not by wall-clock).
	ListVersions(ctx context.Context, contractID string) ([]ContractVersionEntry, error)
}
