package cloudprovider

import "context"

// CloudResourceRepository persists and retrieves CloudResource aggregates.
// Implementations live in the infra layer; this port keeps the domain clean.
type CloudResourceRepository interface {
	// Get returns the CloudResource by ID, or ErrNotFound.
	Get(ctx context.Context, id string) (CloudResource, error)
	// ListByProject returns all CloudResources belonging to a GCP project.
	ListByProject(ctx context.Context, project string) ([]CloudResource, error)
	// Save upserts the aggregate by ID (idempotent).
	Save(ctx context.Context, r CloudResource) error
	// Delete removes the aggregate by ID.
	Delete(ctx context.Context, id string) error
}

// CloudProvisionerPort is the outbound port through which the application layer
// drives actual provisioning operations against a cloud provider. The GCP
// adapter in internal/infra/gcpadapter implements this interface.
//
// OWASP A02: implementations must use ADC (Application Default Credentials)
// exclusively — SA keys must never appear in code, config, or logs.
type CloudProvisionerPort interface {
	// Provision creates or updates the given resource in the cloud provider.
	// On success the returned aggregate carries ResourceStatusProvisioned.
	// On failure it wraps ErrProvisionFailed with provider-specific detail.
	Provision(ctx context.Context, r CloudResource) (CloudResource, error)

	// Deprovision removes the resource from the cloud provider.
	// Returns ErrNotFound if the resource does not exist in the provider.
	Deprovision(ctx context.Context, id string, project string) error
}

// RegionAdvisorPort recommends regions that satisfy a given compliance policy.
// The domain invokes this port to ensure new resources are placed in compliant
// regions before the provisioning step.
type RegionAdvisorPort interface {
	// EUCompliantRegions returns the list of regions that satisfy EU data-residency
	// requirements. The implementation may call a live API or return the hardcoded
	// constant set — the domain does not care which.
	EUCompliantRegions(ctx context.Context) ([]Region, error)

	// IsEUCompliant reports whether the given region satisfies EU data-residency
	// requirements without fetching the full list.
	IsEUCompliant(ctx context.Context, region Region) (bool, error)
}
