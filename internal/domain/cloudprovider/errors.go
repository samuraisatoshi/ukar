package cloudprovider

import "errors"

var (
	// ErrNotFound is returned when a CloudResource does not exist in the repository.
	ErrNotFound = errors.New("cloudprovider: not found")

	// ErrEmptyID is returned when a constructor receives an empty resource ID.
	ErrEmptyID = errors.New("cloudprovider: id must not be empty")

	// ErrEmptyProject is returned when a constructor receives an empty GCP project.
	ErrEmptyProject = errors.New("cloudprovider: project must not be empty")

	// ErrEmptyRegion is returned when NewRegion receives an empty string.
	ErrEmptyRegion = errors.New("cloudprovider: region must not be empty")

	// ErrInvalidResourceType is returned when the ResourceType is not recognised.
	ErrInvalidResourceType = errors.New("cloudprovider: invalid resource type")

	// ErrInvalidBinding is returned when an IAMBinding has an empty member or role.
	ErrInvalidBinding = errors.New("cloudprovider: iam binding member and role must not be empty")

	// ErrProvisionFailed is returned when the cloud provisioner cannot create or
	// update a resource. The concrete adapter wraps this with causal detail.
	ErrProvisionFailed = errors.New("cloudprovider: provision failed")
)
