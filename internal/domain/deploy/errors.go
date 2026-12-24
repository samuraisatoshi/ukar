package deploy

import "errors"

// Construction and pre-condition sentinel errors. Callers compare with
// errors.Is. Port/repository-level sentinels are declared alongside the ports
// (see ports.go).
var (
	// ErrNotFound is returned when a requested resource does not exist in the
	// repository.
	ErrNotFound = errors.New("deploy: resource not found")

	// ErrReadOnlyRepo guards read-only ManifestRepo decorators (EP-117 read
	// filter): a write through them is a programming error, never forwarded.
	ErrReadOnlyRepo = errors.New("deploy: manifest repo is read-only in this context")

	// ErrCompiledRunbookInvalid is returned when a compiled deployment runbook
	// violates a structural invariant (phase order, empty command, plaintext
	// secret, missing runtime name). See NewCompiledRunbook.
	ErrCompiledRunbookInvalid = errors.New("deploy: compiled runbook is invalid")

	// ErrEmptyService is returned when a pipeline or manifest is constructed
	// without a service identifier.
	ErrEmptyService = errors.New("deploy: service must not be empty")

	// ErrInvalidEnv is returned when an unrecognised deployment environment is
	// provided.
	ErrInvalidEnv = errors.New("deploy: invalid environment")

	// ErrInvalidTransition is returned when a pipeline FSM transition is not
	// permitted by the transition table.
	ErrInvalidTransition = errors.New("deploy: invalid pipeline status transition")

	// ErrGateNotMet is returned when a pipeline attempts to advance past a stage
	// while one or more gates are still pending or failed.
	ErrGateNotMet = errors.New("deploy: pipeline gate not met")

	// ErrManifestInvalid is returned when a manifest fails structural validation.
	ErrManifestInvalid = errors.New("deploy: manifest is invalid")

	// ErrRollbackNotAllowed is returned when a rollback is attempted on a
	// pipeline that is not in the promoted state.
	ErrRollbackNotAllowed = errors.New("deploy: rollback is only allowed from promoted state")

	// ErrReconcilerUnavailable is returned when ReconcileService.Reconcile is
	// called but no Reconciler adapter has been wired (nil). The cloud adapter
	// arrives in W6; until then every Reconcile call fails fast.
	ErrReconcilerUnavailable = errors.New("deploy: reconciler adapter is not available")

	// ErrProviderReadFailed is returned when a LiveConfigReader fails to read a
	// service's live config for an operational reason (e.g. cloud CLI auth or
	// reauth failure), as opposed to the service simply being absent (which is a
	// finding, not an error). Handlers map it to 422 so the actionable provider
	// message reaches the caller instead of being masked as a generic 500.
	ErrProviderReadFailed = errors.New("deploy: live config read failed")

	// ErrCyclicDependency is returned when a dependency cycle prevents a
	// complete topological ordering of the entity graph.
	ErrCyclicDependency = errors.New("deploy: cyclic dependency detected")

	// ErrUnresolvedRef is returned when an entity declares a required
	// dependency on an ID that does not exist in the graph.
	ErrUnresolvedRef = errors.New("deploy: unresolved entity reference")

	// ErrMissingAttr is returned when an entity is missing one of its declared
	// RequiredAttributes, or a dependency's RequiredAttribute is absent.
	ErrMissingAttr = errors.New("deploy: missing required attribute")
)
