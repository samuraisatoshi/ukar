package cloudprovider

// CloudResource is the aggregate root for a GCP cloud resource managed by UKAR.
// It carries identity, classification, placement, IAM bindings, and lifecycle
// status. Application-layer timestamps are intentionally omitted here — the
// persistence layer stamps created_at / updated_at alongside the aggregate row.
type CloudResource struct {
	// ID is the stable unique identifier (UUID).
	ID string
	// Type classifies the resource (compute|storage|networking|iam).
	Type ResourceType
	// Region is the GCP region where the resource resides.
	Region Region
	// Project is the GCP project ID that owns the resource.
	Project string
	// IAMBindings is the ordered list of IAM role bindings on this resource.
	IAMBindings []IAMBinding
	// Status is the current lifecycle state of the resource.
	Status ResourceStatus
}

// NewCloudResource constructs a validated CloudResource in the pending state.
//
// Validation rules:
//   - id must be non-empty (ErrEmptyID)
//   - resourceType must be Valid (ErrInvalidResourceType)
//   - project must be non-empty (ErrEmptyProject)
//   - each IAMBinding must have non-empty Member and Role (ErrInvalidBinding)
//
// The IAMBindings slice is copied defensively so later mutation of the input
// does not affect the aggregate.
func NewCloudResource(id string, resourceType ResourceType, region Region, project string, bindings []IAMBinding) (CloudResource, error) {
	if id == "" {
		return CloudResource{}, ErrEmptyID
	}
	if !resourceType.Valid() {
		return CloudResource{}, ErrInvalidResourceType
	}
	if project == "" {
		return CloudResource{}, ErrEmptyProject
	}
	bs := make([]IAMBinding, len(bindings))
	for i, b := range bindings {
		if b.Member == "" || b.Role == "" {
			return CloudResource{}, ErrInvalidBinding
		}
		bs[i] = b
	}
	return CloudResource{
		ID:          id,
		Type:        resourceType,
		Region:      region,
		Project:     project,
		IAMBindings: bs,
		Status:      ResourceStatusPending,
	}, nil
}

// MarkProvisioned transitions the resource to the provisioned state.
// Returns the updated aggregate; the original is not mutated.
func (r CloudResource) MarkProvisioned() CloudResource {
	r.Status = ResourceStatusProvisioned
	return r
}

// MarkFailed transitions the resource to the failed state.
func (r CloudResource) MarkFailed() CloudResource {
	r.Status = ResourceStatusFailed
	return r
}

// MarkDeleted transitions the resource to the deleted state.
func (r CloudResource) MarkDeleted() CloudResource {
	r.Status = ResourceStatusDeleted
	return r
}
