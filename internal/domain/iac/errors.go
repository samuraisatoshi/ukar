package iac

import "errors"

// Sentinel errors for the iac domain. Callers compare with errors.Is; the
// concrete string values are part of the public API and must not change.
var (
	// ErrNotFound is returned when a requested resource, domain, or config key
	// does not exist in the backing store.
	ErrNotFound = errors.New("iac: not found")

	// ErrEmptyName is returned when a constructor receives an empty name or
	// identifier argument.
	ErrEmptyName = errors.New("iac: name must not be empty")

	// ErrInvalidEnv is returned when a ConfigEnv value is not one of the
	// recognised deployment environments.
	ErrInvalidEnv = errors.New("iac: invalid environment")

	// ErrParityViolation is returned when a config key is present in some
	// environments but absent in others, violating the cross-env parity rule.
	ErrParityViolation = errors.New("iac: config parity violation")

	// ErrDriftDetected is returned when a reconciliation pass finds that live
	// infrastructure diverges from the desired state declared in a plan.
	ErrDriftDetected = errors.New("iac: drift detected")

	// ErrDomainCycle is returned when the dependency graph of IaC domains
	// contains a cycle, making a safe apply order impossible.
	ErrDomainCycle = errors.New("iac: dependency cycle detected")

	// ErrInvalidTransition is returned when a DomainStatus FSM transition is
	// not permitted by the domainTransitions table.
	ErrInvalidTransition = errors.New("iac: invalid domain status transition")

	// ErrInspectorUnavailable is returned when Detect is called but no
	// Inspector has been configured in the service ports. Fail-fast: the
	// application layer must never fabricate observed state.
	ErrInspectorUnavailable = errors.New("iac: inspector unavailable")

	// ErrMissingContext is returned when a ConfigKey is missing one or more of
	// the mandatory governance fields: Description, Owner, or Justification.
	ErrMissingContext = errors.New("iac: description, owner, and justification are required")
)
