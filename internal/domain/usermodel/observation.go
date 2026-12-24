// Package usermodel holds the append-only user/host observation domain for
// EP-USER-MODEL-PORTABLE. An Observation is a single, immutable fact learned
// about a user or workspace (a preference, a correction, a confirmation, an
// area of expertise). Nothing here ever hard-deletes or destructively
// mutates an Observation — the only mutation allowed is flipping
// Superseded/SupersedesID when Reconcile picks a winner among conflicting
// observations for the same topic, the same append-only principle used by
// the ICG audit trail (see internal/domain/icg.EntityEvent): history is
// preserved, never rewritten.
package usermodel

import (
	"errors"
	"time"
)

// ObservationType classifies what kind of fact an Observation records.
type ObservationType string

const (
	// ObservationPreference records a stated user/workspace preference
	// (e.g. "prefers dense output, no prose").
	ObservationPreference ObservationType = "preference"
	// ObservationCorrection records the user correcting a prior assumption
	// or agent behavior.
	ObservationCorrection ObservationType = "correction"
	// ObservationConfirmation records the user confirming a fact or
	// decision already on record.
	ObservationConfirmation ObservationType = "confirmation"
	// ObservationExpertise records an observed area of user expertise or
	// familiarity level.
	ObservationExpertise ObservationType = "expertise"
)

// Valid reports whether t is one of the known ObservationType values.
func (t ObservationType) Valid() bool {
	switch t {
	case ObservationPreference, ObservationCorrection, ObservationConfirmation, ObservationExpertise:
		return true
	default:
		return false
	}
}

// Sentinel domain errors for usermodel validation and lookup failures.
var (
	// ErrTopicRequired is returned when Topic is empty. Topic is the
	// grouping key Reconcile uses to find conflicting observations, so it
	// is mandatory on every Observation.
	ErrTopicRequired = errors.New("usermodel: topic is required")
	// ErrClaimRequired is returned when Claim is empty.
	ErrClaimRequired = errors.New("usermodel: claim is required")
	// ErrInvalidObservationType is returned when Type is not one of the
	// known ObservationType constants.
	ErrInvalidObservationType = errors.New("usermodel: invalid observation type")
	// ErrNoObservations is returned by Reconcile when the (workspaceID,
	// topic) partition has no active (non-superseded) observations at all.
	ErrNoObservations = errors.New("usermodel: no active observations for topic")
	// ErrObservationNotFound is returned when a Store lookup by ID misses.
	ErrObservationNotFound = errors.New("usermodel: observation not found")
)

// Observation is a single, append-only fact learned about a user, scoped
// either to one workspace or globally across every workspace.
//
// WorkspaceID == "" means the observation is global (cross-workspace); it is
// its own isolation partition and is never compared against, or reconciled
// with, a specific workspace's observations. HostID identifies the
// provenance agent/tool that produced the observation (e.g. "claude-code",
// "opencode").
//
// Topic is the mandatory grouping key Reconcile uses to find the set of
// observations that might conflict with each other: only observations that
// share the same (WorkspaceID, Topic) pair are ever compared.
//
// Superseded/SupersedesID are the only fields ever mutated after creation —
// set by Reconcile when a later, higher-confidence observation displaces an
// earlier one on the same topic. No row is ever deleted and no other field
// is ever rewritten.
type Observation struct {
	ID          string
	WorkspaceID string
	HostID      string
	Type        ObservationType

	// Topic is the grouping key for Reconcile. Required.
	Topic string

	Claim    string
	Evidence string

	Confidence float64

	// Superseded is true once a Reconcile run has picked a different
	// observation as the winner for this (WorkspaceID, Topic) partition.
	Superseded bool
	// SupersedesID is empty until Superseded is set to true; when set, it
	// holds the ID of the winning Observation that displaced this one
	// (i.e. this observation was superseded BY SupersedesID).
	SupersedesID string

	CreatedAt time.Time
}

// Validate checks the invariants Observe must enforce before persisting:
// Topic, Claim and a known Type are mandatory.
func (o Observation) Validate() error {
	if o.Topic == "" {
		return ErrTopicRequired
	}
	if o.Claim == "" {
		return ErrClaimRequired
	}
	if !o.Type.Valid() {
		return ErrInvalidObservationType
	}
	return nil
}
