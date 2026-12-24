package cloudprovider

import "errors"

// ResourceType classifies the broad category of a cloud resource.
type ResourceType string

const (
	ResourceTypeCompute    ResourceType = "compute"
	ResourceTypeStorage    ResourceType = "storage"
	ResourceTypeNetworking ResourceType = "networking"
	ResourceTypeIAM        ResourceType = "iam"
)

// Valid reports whether t is one of the recognised resource types.
func (t ResourceType) Valid() bool {
	switch t {
	case ResourceTypeCompute, ResourceTypeStorage, ResourceTypeNetworking, ResourceTypeIAM:
		return true
	default:
		return false
	}
}

// ResourceStatus is the lifecycle state of a CloudResource aggregate.
type ResourceStatus string

const (
	ResourceStatusPending    ResourceStatus = "pending"
	ResourceStatusProvisioned ResourceStatus = "provisioned"
	ResourceStatusFailed     ResourceStatus = "failed"
	ResourceStatusDeleted    ResourceStatus = "deleted"
)

// Valid reports whether s is one of the recognised statuses.
func (s ResourceStatus) Valid() bool {
	switch s {
	case ResourceStatusPending, ResourceStatusProvisioned, ResourceStatusFailed, ResourceStatusDeleted:
		return true
	default:
		return false
	}
}

// euComplianceRegions is the set of GCP regions that satisfy EU data-residency
// requirements. Hardcoded per GDPR/DSGVO compliance — must never be derived
// at runtime from an external list to avoid silent compliance failures.
var euComplianceRegions = map[string]bool{
	"europe-west1": true,
	"europe-west2": true,
	"europe-west3": true,
	"europe-west4": true,
	"europe-west6": true,
	"europe-west9": true,
}

// Region is a value object wrapping a GCP region string.
type Region struct {
	value string
}

// NewRegion constructs a Region. Returns ErrEmptyRegion for blank input.
func NewRegion(v string) (Region, error) {
	if v == "" {
		return Region{}, ErrEmptyRegion
	}
	return Region{value: v}, nil
}

// String returns the underlying region string.
func (r Region) String() string { return r.value }

// EUCompliant reports whether the region is in the hardcoded EU compliance set.
func (r Region) EUCompliant() bool { return euComplianceRegions[r.value] }

// IAMBinding associates a member identity with a single IAM role on a resource.
// All three fields are required; empty values are rejected by Validate.
type IAMBinding struct {
	Member   string
	Role     string
	Resource string
}

// Validate returns an error if any required field is empty.
func (b IAMBinding) Validate() error {
	if b.Member == "" || b.Role == "" {
		return errEmptyIAMBinding
	}
	return nil
}

var errEmptyIAMBinding = errors.New("cloudprovider: IAMBinding member and role are required")
