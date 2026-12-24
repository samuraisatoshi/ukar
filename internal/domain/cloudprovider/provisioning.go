package cloudprovider

import (
	"context"
	"errors"
)

// ProvisionRequest carries the parameters for a resource provisioning call.
type ProvisionRequest struct {
	ResourceType string
	Name         string
	Project      string
	Region       string
	Labels       map[string]string
}

// Validate returns an error when any required field is empty.
func (r ProvisionRequest) Validate() error {
	if r.ResourceType == "" || r.Name == "" || r.Project == "" {
		return errors.New("cloudprovider: ProvisionRequest requires ResourceType, Name and Project")
	}
	return nil
}

// ProvisioningFilter narrows a List query over provisioned resources. Empty
// fields are treated as "match any" — an entirely zero filter scoped to a
// project lists every resource in that project.
type ProvisioningFilter struct {
	// Project is the GCP project ID to list within. Required.
	Project string
	// Type, when non-empty, restricts results to a single resource category.
	Type ResourceType
	// Status, when non-empty, restricts results to a single lifecycle state.
	Status ResourceStatus
}

// ResourceRef is the minimal coordinate set needed to address an already
// provisioned resource for deletion. The thin "id" alone is insufficient for a
// cloud provider — type, project and region disambiguate the API call — so the
// domain models the full reference explicitly (DDD: make the implicit explicit).
type ResourceRef struct {
	// ID is the provider-side resource name/identifier.
	ID string
	// Type classifies which provider API owns the resource.
	Type ResourceType
	// Project is the owning GCP project ID.
	Project string
	// Region is the placement region (zone is derived from it for compute).
	Region Region
}

// Validate reports the first structural problem with the reference, or nil.
func (r ResourceRef) Validate() error {
	if r.ID == "" {
		return ErrEmptyID
	}
	if !r.Type.Valid() {
		return ErrInvalidResourceType
	}
	if r.Project == "" {
		return ErrEmptyProject
	}
	return nil
}

// ProvisioningService is the outbound port driving full lifecycle operations
// against a cloud provider: create, list, delete and IAM binding. It is a
// richer companion to CloudProvisionerPort and is implemented in the infra
// layer (internal/infra/gcpadapter).
//
// OWASP A02: implementations authenticate exclusively via ADC. Service-account
// key material must never be accepted as a parameter, logged, or echoed back.
type ProvisioningService interface {
	// Create provisions the resource in the cloud provider and returns the
	// aggregate marked provisioned, or the aggregate marked failed wrapping
	// ErrProvisionFailed.
	Create(ctx context.Context, r CloudResource) (CloudResource, error)

	// List returns the resources in the provider matching the filter.
	List(ctx context.Context, filter ProvisioningFilter) ([]CloudResource, error)

	// Delete removes the referenced resource. Returns ErrNotFound if it does
	// not exist in the provider.
	Delete(ctx context.Context, ref ResourceRef) error

	// BindIAM adds a (member, role) IAM binding to the resource's project and
	// returns the aggregate with the binding appended. Both member and role
	// must be non-empty (ErrInvalidBinding otherwise).
	BindIAM(ctx context.Context, r CloudResource, member, role string) (CloudResource, error)
}
