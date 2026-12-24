package runbookforge

import "context"

// Store is the domain port for RunbookCandidate persistence. Infra adapters
// (postgres) satisfy it; the domain and app layers depend only on this
// abstraction (Dependency Inversion). Mirrors skillforge.Store.
//
// Concurrency model: CreateCandidate + IncrementCandidate replace a naive UPSERT
// because a candidate's identity is a growing SET of observed commands anchored
// on the op signature. GetCandidateByHash + CreateCandidate is a check-then-act
// at the app layer; the op_signature_hash UNIQUE constraint (scoped per
// workspace) is the safety net for a concurrent double-create
// (ErrCandidateAlreadyExists), and IncrementCandidate's UPDATE is a single
// atomic statement (never read-then-write on the counter).
type Store interface {
	// CreateCandidate persists a brand-new candidate — the first confirmed
	// repetition of an op (ReuseCount is always >=2 at this point). Returns
	// ErrCandidateAlreadyExists on an op_signature_hash collision within the
	// workspace; the caller recovers via GetCandidateByHash + IncrementCandidate.
	CreateCandidate(ctx context.Context, candidate RunbookCandidate) error

	// IncrementCandidate atomically bumps reuse_count by 1 and appends
	// occurrenceID to source_occurrence_ids (and refreshes sample_masked) for the
	// candidate identified by id, in a single UPDATE. occurrenceID is a per-
	// execution identity (never the command content): the dominant case is an
	// agent re-running the IDENTICAL command, so a content key would be swallowed
	// after the second run and reuse_count could never pass 2. Implementations
	// must be idempotent on occurrenceID: if it is already present, the row (and
	// reuse_count) must not change. Returns ErrCandidateNotFound if id is absent.
	IncrementCandidate(ctx context.Context, id, occurrenceID, sampleMasked string) error

	// GetCandidateByHash retrieves a candidate by (workspaceID, opSignatureHash).
	// Returns ErrCandidateNotFound when no matching row exists. Used by the app
	// layer to recover from a CreateCandidate race (ErrCandidateAlreadyExists)
	// and by the detection slice to find an already-tracked op signature.
	GetCandidateByHash(ctx context.Context, workspaceID, opSignatureHash string) (RunbookCandidate, error)

	// GetCandidate retrieves a candidate by its ID (workspace-scoped).
	// Returns ErrCandidateNotFound when no matching row exists.
	GetCandidate(ctx context.Context, workspaceID, id string) (RunbookCandidate, error)

	// ListCandidates returns a workspace's candidates filtered by status. An
	// empty status applies no status filter.
	ListCandidates(ctx context.Context, workspaceID string, status CandidateStatus) ([]RunbookCandidate, error)

	// SaveCandidate persists the mutable lifecycle fields (Status,
	// PromotedRunbookID) of an existing candidate, identified by (WorkspaceID,
	// ID) — used after Promote/Reject. It MUST NOT touch
	// ReuseCount/SourceCommands, owned exclusively by
	// IncrementCandidate/CreateCandidate.
	SaveCandidate(ctx context.Context, candidate RunbookCandidate) error
}
