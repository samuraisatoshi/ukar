package contract

import "time"

// Contract is the aggregate root of the contract bounded context (EP-CONTRACT-GOV).
// It models a canonical, versioned agreement (REST API, event schema, gRPC,
// SDK package, or data taxonomy) owned by one workspace and consumed by any
// number of dependent workspaces (tracked separately — see ContractDependent).
type Contract struct {
	// ID is the stable contract identifier.
	ID string
	// ContractType classifies the kind of contract.
	ContractType ContractType
	// OwnerWorkspaceID is the workspace authoritative for this contract — only
	// it may register new versions.
	OwnerWorkspaceID string
	// OwnerDomain is the feature/domain within OwnerWorkspaceID that actually
	// produces this contract (e.g. "contract-governance", "billing" — free-form,
	// workspace-specific vocabulary, not a fixed UKAR enum). Ownership for write
	// authority is the (OwnerWorkspaceID, OwnerDomain) tuple, not workspace
	// alone — two domains in the same workspace are distinct producers.
	// Mutable via Save (unlike OwnerWorkspaceID, which is immutable) so a
	// contract registered before this field existed can be corrected.
	OwnerDomain string
	// Version is the current SemVer of the contract.
	Version SemVer
	// Status is the current lifecycle state.
	Status ContractStatus
	// ContentHash is the hash of the last registered content — drives
	// idempotent re-registration (same hash = no-op, no version bump).
	ContentHash string
	// VaultPath is the vault-relative path of the canonical document.
	VaultPath string
	// LinkedSymbolFQN optionally correlates this contract to a code-level
	// symbol registered in the domain map (domainmap_contract-register) —
	// consumed by the evolution gate (CD-CONTRACT-C1) to prove breakage.
	// Empty when the contract has no code-level correlate (spec-only).
	LinkedSymbolFQN string
	// RequiredEnv declares, per logical target service, the env var keys any
	// deployment of that service must carry in its manifest — consumed by
	// deploy_preflight as the blocking `contract-required-env` check
	// (CD-CONTRACT-REQUIRED-ENV). Always stored NORMALIZED (see
	// NormalizeRequiredEnv); nil = no declaration. Changes flow through the
	// content hash, so a required_env change is a version bump with changelog
	// and evolution-gate coverage, never a silent metadata edit.
	RequiredEnv map[string][]string
	// CreatedAt is the first-registration timestamp, supplied by the caller.
	CreatedAt time.Time
	// UpdatedAt is the timestamp of the last version bump.
	UpdatedAt time.Time
}

// NewContract constructs a Contract in StatusDraft at FirstSemVer, validating
// mandatory fields. createdAt is supplied by the caller — the domain does not
// read the clock.
func NewContract(id string, contractType ContractType, ownerWorkspaceID, ownerDomain, vaultPath, contentHash string, createdAt time.Time) (Contract, error) {
	if id == "" {
		return Contract{}, ErrEmptyContractID
	}
	if !contractType.Valid() {
		return Contract{}, ErrInvalidContractType
	}
	if ownerWorkspaceID == "" {
		return Contract{}, ErrEmptyOwnerWorkspaceID
	}
	if ownerDomain == "" {
		return Contract{}, ErrEmptyOwnerDomain
	}
	if vaultPath == "" {
		return Contract{}, ErrEmptyVaultPath
	}
	if contentHash == "" {
		return Contract{}, ErrEmptyContentHash
	}
	return Contract{
		ID:               id,
		ContractType:     contractType,
		OwnerWorkspaceID: ownerWorkspaceID,
		OwnerDomain:      ownerDomain,
		Version:          FirstSemVer,
		Status:           StatusDraft,
		ContentHash:      contentHash,
		VaultPath:        vaultPath,
		CreatedAt:        createdAt,
		UpdatedAt:        createdAt,
	}, nil
}

// Bump advances Version by severity and records the new content hash. Returns
// ErrInvalidBumpSeverity for an unrecognised severity, or ErrVersionRegression
// if the computed next version would not be strictly greater than the current
// one — a domain invariant enforced here, not left to the application layer
// (CD-CONTRACT-A1 scope doc).
func (c *Contract) Bump(severity BumpSeverity, newContentHash string, updatedAt time.Time) error {
	next, err := c.Version.Bump(severity)
	if err != nil {
		return err
	}
	if next.Compare(c.Version) <= 0 {
		return ErrVersionRegression
	}
	c.Version = next
	c.ContentHash = newContentHash
	c.UpdatedAt = updatedAt
	return nil
}

// TransitionStatus moves the Contract to next, returning
// ErrInvalidStatusTransition when the move is not allowed by the FSM.
func (c *Contract) TransitionStatus(next ContractStatus) error {
	if !c.Status.CanTransitionTo(next) {
		return ErrInvalidStatusTransition
	}
	c.Status = next
	return nil
}
