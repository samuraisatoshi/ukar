package skillforge

import "context"

// Store is the domain port for SkillCandidate persistence. The postgres
// adapter satisfies this interface; the domain and application layers depend
// only on this abstraction (Dependency Inversion).
//
// Concurrency model: CreateCandidate + IncrementCandidate replace a naive
// single-key UPSERT because a candidate's identity cannot be derived from any
// one KBEntry's text (see CandidateDetectionService.recordConfirmedMatch for
// why) — it is a growing SET of KB entry IDs. FindCandidateByKBEntryID +
// CreateCandidate is therefore a check-then-act sequence at the app layer;
// the trigger_phrase_hash UNIQUE constraint is the safety net that catches a
// concurrent double-create race (see ErrCandidateAlreadyExists), and
// IncrementCandidate's UPDATE is itself a single atomic statement (never
// read-then-write on the counter).
type Store interface {
	// CreateCandidate persists a brand-new candidate — the first confirmed
	// repetition of a procedure (ReuseCount is always >=2 at this point, see
	// NewSkillCandidate). Returns ErrCandidateAlreadyExists on a
	// trigger_phrase_hash collision (two concurrent detections both anchored
	// on the same historical KB entry); the caller is expected to recover via
	// GetCandidateByHash + IncrementCandidate rather than losing the
	// confirmed match.
	CreateCandidate(ctx context.Context, candidate SkillCandidate) error

	// IncrementCandidate atomically bumps reuse_count by 1 and appends
	// newKBID (and newCardID, when non-empty) to source_kb_ids/source_card_ids
	// for the candidate identified by id, in a single UPDATE — never
	// read-then-write, since concurrent KB publishes can race on the same
	// candidate. Implementations must be idempotent: if newKBID is already
	// present in source_kb_ids, the row (and reuse_count) must not change.
	// Returns ErrCandidateNotFound if id does not exist.
	IncrementCandidate(ctx context.Context, id, newKBID, newCardID string) error

	// FindCandidateByKBEntryID returns the candidate (if any) whose
	// SourceKBIDs already contains kbEntryID — used to detect that a newly
	// confirmed match extends an already-tracked pattern rather than starting
	// a new one. Returns ErrCandidateNotFound when none matches.
	FindCandidateByKBEntryID(ctx context.Context, kbEntryID string) (SkillCandidate, error)

	// GetCandidateByHash retrieves a candidate by its trigger phrase hash.
	// Returns ErrCandidateNotFound when no matching row exists. Used by the
	// app layer to recover from a CreateCandidate race (see
	// ErrCandidateAlreadyExists).
	GetCandidateByHash(ctx context.Context, triggerPhraseHash string) (SkillCandidate, error)

	// GetCandidate retrieves a candidate by its ID.
	// Returns ErrCandidateNotFound when no matching row exists.
	GetCandidate(ctx context.Context, id string) (SkillCandidate, error)

	// ListCandidates returns candidates filtered by status. An empty status
	// applies no filter (returns candidates in every status).
	ListCandidates(ctx context.Context, status CandidateStatus) ([]SkillCandidate, error)

	// SaveCandidate persists the mutable lifecycle fields (Status,
	// PromotedPath) of an existing candidate, identified by ID — used after
	// Promote/Reject. It MUST NOT touch ReuseCount/SourceKBIDs/SourceCardIDs,
	// which are owned exclusively by IncrementCandidate/CreateCandidate.
	SaveCandidate(ctx context.Context, candidate SkillCandidate) error
}
