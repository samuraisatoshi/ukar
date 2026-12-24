package contract

import "time"

// ContractDependent records that DependentWorkspaceID/DependentDomain depends
// on ContractID and wants to be notified automatically (via A2A,
// CD-CONTRACT-B2) whenever the contract changes. A workspace may legitimately
// subscribe to the same contract from more than one domain — each is a
// distinct consumer with its own notification needs, so the identity of a
// dependent is the (ContractID, DependentWorkspaceID, DependentDomain) tuple.
type ContractDependent struct {
	ContractID           string
	DependentWorkspaceID string
	// DependentDomain is the feature/domain within DependentWorkspaceID that
	// actually consumes the contract — free-form, workspace-specific
	// vocabulary, same convention as Contract.OwnerDomain.
	DependentDomain string
	RegisteredAt    time.Time
}

// NewContractDependent constructs a ContractDependent, validating that the
// dependent is not the contract's own producer (same workspace AND same
// domain — a different domain in the owner's own workspace is a legitimate,
// distinct consumer, not a self-dependency) and that required fields are
// non-empty.
func NewContractDependent(contractID, ownerWorkspaceID, ownerDomain, dependentWorkspaceID, dependentDomain string, registeredAt time.Time) (ContractDependent, error) {
	if contractID == "" {
		return ContractDependent{}, ErrEmptyContractID
	}
	if dependentWorkspaceID == "" {
		return ContractDependent{}, ErrEmptyDependentWorkspaceID
	}
	if dependentDomain == "" {
		return ContractDependent{}, ErrEmptyDependentDomain
	}
	if dependentWorkspaceID == ownerWorkspaceID && dependentDomain == ownerDomain {
		return ContractDependent{}, ErrSelfDependency
	}
	return ContractDependent{
		ContractID:           contractID,
		DependentWorkspaceID: dependentWorkspaceID,
		DependentDomain:      dependentDomain,
		RegisteredAt:         registeredAt,
	}, nil
}
