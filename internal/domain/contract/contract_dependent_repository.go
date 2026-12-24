package contract

import "context"

// ContractDependentRepository defines the persistence port for dependent
// registrations. The infra implementation (CD-CONTRACT-A3) must make Add
// idempotent: registering the same (ContractID, DependentWorkspaceID) pair
// twice is a no-op, not an error and not a duplicate row — this is what lets
// the application layer (CD-CONTRACT-B2) safely re-notify-check without
// double-registering.
type ContractDependentRepository interface {
	// Add registers d as a dependent. Idempotent: adding the same pair again
	// does not duplicate the record.
	Add(ctx context.Context, d ContractDependent) error

	// Remove un-registers the (dependentWorkspaceID, dependentDomain) pair as a
	// dependent of contractID. Idempotent: removing a non-existent triple is a
	// no-op.
	Remove(ctx context.Context, contractID, dependentWorkspaceID, dependentDomain string) error

	// ListByContract returns every dependent registered for contractID.
	ListByContract(ctx context.Context, contractID string) ([]ContractDependent, error)

	// ListByDependent returns every contract dependentWorkspaceID has
	// registered against.
	ListByDependent(ctx context.Context, dependentWorkspaceID string) ([]ContractDependent, error)
}
