package iac

import (
	"context"
	"time"
)

// Clock is the port through which the application layer supplies wall-clock
// time. The domain never reads the system clock directly; adapters inject a
// real clock at the composition root (and a fixed clock in tests).
type Clock interface {
	// Now returns the current time.
	Now() time.Time
}

// ConfigRepo persists and retrieves configuration keys scoped by deployment
// environment.
//
// ISP: this interface has ≤5 methods. Callers that only need reads should
// accept ConfigReader (a sub-set defined in the application layer if needed).
type ConfigRepo interface {
	// Get returns the ConfigKey identified by name and env, or ErrNotFound.
	Get(ctx context.Context, name string, env ConfigEnv) (ConfigKey, error)
	// List returns all ConfigKeys for the given environment.
	List(ctx context.Context, env ConfigEnv) ([]ConfigKey, error)
	// Upsert creates or updates a ConfigKey (idempotent, keyed by Name+Env).
	Upsert(ctx context.Context, key ConfigKey) error
	// Delete removes the ConfigKey identified by name and env.
	Delete(ctx context.Context, name string, env ConfigEnv) error
}

// DomainRepo persists and retrieves IaC domain aggregates.
//
// ISP: this interface has ≤5 methods.
type DomainRepo interface {
	// Get returns the IaCDomain by name, or ErrNotFound.
	Get(ctx context.Context, name string) (IaCDomain, error)
	// List returns all IaC domains known to the repository.
	List(ctx context.Context) ([]IaCDomain, error)
	// Save upserts the domain aggregate by name (idempotent).
	Save(ctx context.Context, d IaCDomain) error
}

// DriftRepo persists drift reports and retrieves the most recent one for a
// given domain.
//
// ISP: this interface has ≤5 methods.
type DriftRepo interface {
	// Save persists a DriftReport for the named domain.
	Save(ctx context.Context, domain string, r DriftReport) error
	// Latest returns the most recently saved DriftReport for domain, or
	// ErrNotFound if no report has been saved.
	Latest(ctx context.Context, domain string) (DriftReport, error)
}

// Inspector observes the live state of an IaC domain in the cloud provider.
// The concrete adapter (Terraform / cloud SDK) arrives in a later wave; this
// port isolates the application layer from that implementation.
//
// ISP: this interface has ≤5 methods (currently 1).
type Inspector interface {
	// Observe queries the live infrastructure for the named domain and returns
	// its current observed state as an IaCDomain. Returns ErrNotFound if the
	// domain has no live state (never applied).
	Observe(ctx context.Context, domain string) (IaCDomain, error)
}
