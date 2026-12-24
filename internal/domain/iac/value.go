package iac

import "github.com/samuraisatoshi/ukar/internal/domain/shared"

// ConfigEnv is an alias for shared.Env — the canonical deployment environment type.
type ConfigEnv = shared.Env

const (
	ConfigEnvDev     = shared.EnvDev
	ConfigEnvQA      = shared.EnvQA
	ConfigEnvHml     = shared.EnvHml
	ConfigEnvStaging = shared.EnvStaging
	ConfigEnvProd    = shared.EnvProd
)

// DomainStatus is the lifecycle state of an IaC domain aggregate.
type DomainStatus string

const (
	// DomainStatusPlanned means the domain has been declared but never applied.
	DomainStatusPlanned DomainStatus = "planned"
	// DomainStatusApplied means the last apply completed successfully and the
	// live infrastructure matches the desired state.
	DomainStatusApplied DomainStatus = "applied"
	// DomainStatusDrifted means the live infrastructure has diverged from the
	// desired state recorded in the last apply.
	DomainStatusDrifted DomainStatus = "drifted"
	// DomainStatusFailed means the last apply attempt ended in an error.
	DomainStatusFailed DomainStatus = "failed"
)

// Valid reports whether s is one of the recognised domain statuses.
func (s DomainStatus) Valid() bool {
	switch s {
	case DomainStatusPlanned, DomainStatusApplied,
		DomainStatusDrifted, DomainStatusFailed:
		return true
	default:
		return false
	}
}

// DriftKind classifies the nature of a detected infrastructure drift.
type DriftKind string

const (
	// DriftKindAdded means a resource or attribute is present in the live
	// infrastructure but absent from the desired state.
	DriftKindAdded DriftKind = "added"
	// DriftKindRemoved means a resource or attribute is declared in the desired
	// state but absent from the live infrastructure.
	DriftKindRemoved DriftKind = "removed"
	// DriftKindChanged means a resource attribute differs between the desired
	// state and the live infrastructure.
	DriftKindChanged DriftKind = "changed"
)

// Valid reports whether k is one of the recognised drift kinds.
func (k DriftKind) Valid() bool {
	switch k {
	case DriftKindAdded, DriftKindRemoved, DriftKindChanged:
		return true
	default:
		return false
	}
}

// ResourceKind is an open string identifying the type of an infrastructure
// resource (e.g. "gcp_cloud_run_service", "gcp_pubsub_topic"). It is
// deliberately open so new resource types do not require a code change.
type ResourceKind string
