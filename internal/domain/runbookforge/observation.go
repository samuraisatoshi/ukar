package runbookforge

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ErrObservationNotFound is returned by ObservationStore when no row matches.
var ErrObservationNotFound = errors.New("runbookforge: observation not found")

// Observation is the first-sighting memory that the runbook detector needs and
// skillforge gets for free from the KB corpus. The acceptance rule is "a single
// occurrence does not create a candidate, a repeat does", so the very first
// sighting of an op signature has to be remembered somewhere cheaper than a
// RunbookCandidate (which only ever exists at reuse_count>=2). An Observation is
// that record: one row per (WorkspaceID, OpSignatureHash). Its CandidateID is
// empty until a second sighting promotes the signature into a candidate, after
// which the row doubles as the alias index that maps this signature back to its
// candidate (so a later, lexically different repeat matched by embedding can be
// merged into the same candidate instead of starting a new one).
type Observation struct {
	ID                string    `json:"id"`
	WorkspaceID       string    `json:"workspace_id"`
	OpSignatureHash   string    `json:"op_signature_hash"`
	OpSkeleton        string    `json:"op_skeleton"`
	SampleMasked      string    `json:"sample_masked"`
	FirstOccurrenceID string    `json:"first_occurrence_id"`
	CandidateID       string    `json:"candidate_id,omitempty"` // empty = not yet promoted to a candidate
	Embedding         []float32 `json:"-"`                      // optional; nil when the embedder is not wired
	CreatedAt         time.Time `json:"created_at"`
}

// NewObservation builds a first-sighting record from an already-normalized op
// skeleton. embedding may be nil (the detector runs exact-hash-only when no
// Embedder is wired). firstOccurrenceID is the per-execution identity of this
// sighting, carried so that when a second sighting creates the candidate both
// occurrences are counted.
func NewObservation(workspaceID, opSkeleton, sampleMasked, firstOccurrenceID string, embedding []float32) (Observation, error) {
	if strings.TrimSpace(workspaceID) == "" {
		return Observation{}, ErrEmptyWorkspace
	}
	if strings.TrimSpace(opSkeleton) == "" {
		return Observation{}, ErrEmptySkeleton
	}
	return Observation{
		ID:                uuid.NewString(),
		WorkspaceID:       workspaceID,
		OpSignatureHash:   OpSignatureHash(opSkeleton),
		OpSkeleton:        opSkeleton,
		SampleMasked:      strings.TrimSpace(sampleMasked),
		FirstOccurrenceID: strings.TrimSpace(firstOccurrenceID),
		Embedding:         embedding,
		CreatedAt:         time.Now().UTC(),
	}, nil
}

// ObservationStore is the domain port for first-sighting persistence and the
// signature alias index. Infra adapters (postgres + pgvector) satisfy it; the
// app layer depends only on this abstraction.
type ObservationStore interface {
	// UpsertSighting records obs iff (WorkspaceID, OpSignatureHash) is new,
	// returning isNew=true with the stored row. When the signature was already
	// sighted it inserts nothing and returns isNew=false with the EXISTING row
	// (INSERT ... ON CONFLICT DO NOTHING, then SELECT) — atomic against a
	// concurrent first-sighting race so two simultaneous first sightings cannot
	// both be treated as new.
	UpsertSighting(ctx context.Context, obs Observation) (isNew bool, stored Observation, err error)

	// LinkCandidate sets candidate_id on the observation identified by
	// (workspaceID, opSignatureHash) — called once, when a second sighting
	// creates the candidate, and again to alias a fuzzy-matched signature onto an
	// existing candidate. Returns ErrObservationNotFound when no row matches.
	LinkCandidate(ctx context.Context, workspaceID, opSignatureHash, candidateID string) error

	// SearchSimilar returns prior observations whose embedding is nearest to
	// queryEmbedding (pgvector cosine distance), bounded by k and scoped to the
	// workspace, nearest first. Implementations without a vector backend, or when
	// queryEmbedding is empty, return (nil, nil) — the detector then runs
	// exact-hash-only.
	SearchSimilar(ctx context.Context, workspaceID string, queryEmbedding []float32, k int) ([]Observation, error)
}
