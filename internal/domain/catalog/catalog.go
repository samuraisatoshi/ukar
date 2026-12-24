package catalog

import (
	"errors"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// Sentinel errors.
var (
	ErrNotFound             = errors.New("catalog: entry not found")
	ErrInvalidEntry         = errors.New("catalog: entry is invalid")
	ErrMissingDescription   = errors.New("catalog: description is required")
	ErrMissingOwner         = errors.New("catalog: owner is required")
	ErrMissingJustification = errors.New("catalog: justification is required")
	ErrDuplicateEntry       = errors.New("catalog: entry already exists")
)

// CatalogEntryType classifies the kind of infrastructure object being catalogued.
type CatalogEntryType string

const (
	// EntryTypeEnvVar is an environment variable consumed by a service at runtime.
	EntryTypeEnvVar CatalogEntryType = "env_var"
	// EntryTypeSecret is a GCP Secret Manager secret (or equivalent).
	EntryTypeSecret CatalogEntryType = "secret"
	// EntryTypeParameter is a GCP Cloud Run env-mapped parameter (SSM-style).
	EntryTypeParameter CatalogEntryType = "parameter"
	// EntryTypeCredential is a service account key, API key, or similar credential.
	EntryTypeCredential CatalogEntryType = "credential"
	// EntryTypeServiceDep is a runtime dependency on an internal or external service endpoint.
	EntryTypeServiceDep CatalogEntryType = "service_dep"
	// EntryTypeInfraDep is a dependency on a managed infra resource (bucket, queue, topic).
	EntryTypeInfraDep CatalogEntryType = "infra_dep"
)

// Valid reports whether t is a recognised entry type.
func (t CatalogEntryType) Valid() bool {
	switch t {
	case EntryTypeEnvVar, EntryTypeSecret, EntryTypeParameter,
		EntryTypeCredential, EntryTypeServiceDep, EntryTypeInfraDep:
		return true
	default:
		return false
	}
}

// CatalogEnv is an alias for shared.Env — the canonical deployment environment type.
type CatalogEnv = shared.Env

const (
	EnvDev     = shared.EnvDev
	EnvQA      = shared.EnvQA
	EnvHml     = shared.EnvHml
	EnvStaging = shared.EnvStaging
	EnvProd    = shared.EnvProd
)

// CatalogLifecycle is the operational lifecycle state of a catalog entry.
type CatalogLifecycle string

const (
	// LifecyclePlanned means the entry is declared but the resource is not yet live.
	LifecyclePlanned CatalogLifecycle = "planned"
	// LifecycleActive means the resource is live and actively consumed.
	LifecycleActive CatalogLifecycle = "active"
	// LifecycleDeprecated means the resource is scheduled for removal.
	LifecycleDeprecated CatalogLifecycle = "deprecated"
)

// Valid reports whether l is a recognised lifecycle state.
func (l CatalogLifecycle) Valid() bool {
	switch l {
	case LifecyclePlanned, LifecycleActive, LifecycleDeprecated:
		return true
	default:
		return false
	}
}

// CatalogEntry is the aggregate root of the catalog domain.
//
// Every infrastructure object (env var, secret, parameter, credential,
// service dependency, infra dependency) that appears in code or manifests
// MUST have a registered CatalogEntry with non-empty Description, Owner,
// and Justification before it can be referenced. This invariant is the
// UKAR governance gate: no cloud object without a catalog record.
type CatalogEntry struct {
	ID            string
	Type          CatalogEntryType
	Name          string
	Env           CatalogEnv
	Service       string
	Description   string
	Owner         string
	Justification string
	Sensitive     bool
	Lifecycle     CatalogLifecycle
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Validate enforces catalog invariants. Returns the first violation found.
// Callers MUST invoke Validate before persisting or consuming a CatalogEntry.
func (e CatalogEntry) Validate() error {
	if !e.Type.Valid() {
		return ErrInvalidEntry
	}
	if e.Name == "" {
		return ErrInvalidEntry
	}
	if !e.Env.Valid() {
		return ErrInvalidEntry
	}
	if e.Service == "" {
		return ErrInvalidEntry
	}
	if e.Description == "" {
		return ErrMissingDescription
	}
	if e.Owner == "" {
		return ErrMissingOwner
	}
	if e.Justification == "" {
		return ErrMissingJustification
	}
	if !e.Lifecycle.Valid() {
		return ErrInvalidEntry
	}
	return nil
}
