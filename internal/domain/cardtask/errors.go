package cardtask

import "errors"

var (
	// ErrEmptyTaskID is returned when a CardTask is constructed without an ID.
	ErrEmptyTaskID = errors.New("cardtask: task ID must not be empty")

	// ErrEmptyCardID is returned when a CardTask lacks its origin card reference
	// — mandatory for traceability (RF-15).
	ErrEmptyCardID = errors.New("cardtask: card_id must not be empty")

	// ErrEmptyCardSummary is returned when a CardTask has no card_summary.
	// card_summary is the only Card context passed to the teammate (RF-16).
	ErrEmptyCardSummary = errors.New("cardtask: card_summary must not be empty")

	// ErrEmptyUnit is returned when a TaskContract has no unit definition.
	ErrEmptyUnit = errors.New("cardtask: unit name and type must not be empty")

	// ErrInvalidUnitType is returned when the unit type is not one of the
	// recognised DDD boundary kinds (aggregate, class, interface).
	ErrInvalidUnitType = errors.New("cardtask: unit type must be aggregate, class, or interface")

	// ErrInvalidTransition is returned when a status move is not permitted by
	// the CardTask FSM.
	ErrInvalidTransition = errors.New("cardtask: transition not allowed by FSM")

	// ErrEmptyDiscardReason is returned when Discard is called with an empty
	// reason — mandatory so the audit trail explains why a task was dropped
	// (CD-CARDTASK-DISCARDED-STATE).
	ErrEmptyDiscardReason = errors.New("cardtask: discard reason must not be empty")

	// ErrNotFound is returned when a CardTask lookup finds no matching record.
	ErrNotFound = errors.New("cardtask: not found")

	// ErrDuplicate is returned when persisting a CardTask (or its contract)
	// whose ID already exists in the workspace — surfaced as HTTP 409 so
	// callers can distinguish a collision from an internal failure.
	ErrDuplicate = errors.New("cardtask: task already exists")

	// ErrNotAllValidated is returned by IntegrateService when one or more
	// CardTasks for the card are not yet in validated or integrated status.
	ErrNotAllValidated = errors.New("cardtask: not all tasks validated")

	// ErrConflictsUnresolved is returned by IntegrateService when an
	// IntegrationBrief synthesised from the card's ValidationReports surfaces
	// one or more real Conflicts — the caller must review them (via
	// cardtask.synthesize) before retrying integrate.
	ErrConflictsUnresolved = errors.New("cardtask: unresolved conflicts — review IntegrationBrief before integrating")

	// ErrNonAtomicUnit is returned when a TaskContract's unit_name reads as
	// an umbrella of several units (list separators) or its
	// acceptance_criteria exceed the atomic-task budget (max 6, no exact
	// duplicates) — a CardTask must map to exactly one atomic DDD unit of
	// delivery (CD-CARDTASK-ATOMIC-CONTRACT). Wrapping errors state the
	// violated rule and how to fix it (split into N atomic tasks).
	ErrNonAtomicUnit = errors.New("cardtask: unit is not atomic")

	// ErrDependencyNotValidated is returned by DispatchService.Dispatch when
	// Contract.Dependencies references a CardTask that has not yet reached
	// StatusValidated (CD-CARDTASK-DEPS-ENFORCE) — the dependency is real but
	// not satisfied yet, distinct from ErrNotFound (dependency does not exist).
	ErrDependencyNotValidated = errors.New("cardtask: dependency not validated")

	// ErrMissingSatisfiesCriteria is returned by cardtask.decompose when the
	// parent Card has acceptance criteria but a unit declares no valid index
	// into them (CD-SPRINT-VALUE-BINDING) — every task must be traceable to
	// the value it advances when the card has any criteria to advance.
	ErrMissingSatisfiesCriteria = errors.New("cardtask: unit satisfies no valid acceptance criterion of the parent card")

	// ErrNoDeliveries is returned by cardtask.decompose under card policy v2 when the vault doc of the card cannot give
	// a usable list of deliveries: the card has no doc, the doc is missing or unreadable, the section has no item, or
	// the section has more items than a card may have (CD-GROOMING-DET-DELIVERY-DECOMPOSE). The caller fixes the doc.
	ErrNoDeliveries = errors.New("cardtask: the doc of the card gives no usable list of deliveries")
)
