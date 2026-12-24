package contract

import "errors"

var (
	// ErrEmptyContractID is returned when a Contract is constructed without an ID.
	ErrEmptyContractID = errors.New("contract: id must not be empty")

	// ErrInvalidContractType is returned when contract_type is not one of the
	// recognised kinds (rest-api, event-schema, grpc, sdk-package, data-taxonomy).
	ErrInvalidContractType = errors.New("contract: contract_type must be rest-api, event-schema, grpc, sdk-package, or data-taxonomy")

	// ErrEmptyOwnerWorkspaceID is returned when a Contract lacks its owning
	// workspace — mandatory for authority and notification routing.
	ErrEmptyOwnerWorkspaceID = errors.New("contract: owner_workspace_id must not be empty")

	// ErrEmptyOwnerDomain is returned when a Contract lacks its owning
	// feature/domain within the workspace — mandatory so that two domains in
	// the same workspace are distinguishable producers (CD-CONTRACT-DOMAIN-REF).
	ErrEmptyOwnerDomain = errors.New("contract: owner_domain must not be empty")

	// ErrEmptyVaultPath is returned when a Contract has no vault document path.
	ErrEmptyVaultPath = errors.New("contract: vault_path must not be empty")

	// ErrEmptyContentHash is returned when a Contract is registered without a
	// content hash — the hash is what drives idempotent re-registration.
	ErrEmptyContentHash = errors.New("contract: content_hash must not be empty")

	// ErrInvalidSemVer is returned when a version string does not parse as
	// major.minor.patch.
	ErrInvalidSemVer = errors.New("contract: version string is not valid semver (expected major.minor.patch)")

	// ErrInvalidBumpSeverity is returned when a bump severity is not major,
	// minor, or patch.
	ErrInvalidBumpSeverity = errors.New("contract: bump severity must be major, minor, or patch")

	// ErrVersionRegression is returned when a version bump would not strictly
	// increase the current version — a domain invariant, not just an app
	// validation (CD-CONTRACT-A1 scope doc).
	ErrVersionRegression = errors.New("contract: version bump must produce a version greater than the current one")

	// ErrInvalidStatusTransition is returned when a status move is not
	// permitted by the Contract lifecycle FSM (draft->stable->deprecated->sunset).
	ErrInvalidStatusTransition = errors.New("contract: status transition not allowed by FSM")

	// ErrNotFound is returned when a Contract lookup finds no matching record.
	ErrNotFound = errors.New("contract: not found")

	// ErrEmptyDependentWorkspaceID is returned when a ContractDependent is
	// constructed without a dependent workspace ID.
	ErrEmptyDependentWorkspaceID = errors.New("contract: dependent_workspace_id must not be empty")

	// ErrEmptyDependentDomain is returned when a ContractDependent is
	// constructed without a dependent feature/domain (CD-CONTRACT-DOMAIN-REF).
	ErrEmptyDependentDomain = errors.New("contract: dependent_domain must not be empty")

	// ErrSelfDependency is returned when a (workspace, domain) tries to
	// register itself as a dependent of its own contract — meaningless
	// (CD-CONTRACT-A2). A different domain in the SAME workspace as the owner
	// is a legitimate, distinct dependent, not a self-dependency.
	ErrSelfDependency = errors.New("contract: a workspace+domain cannot depend on its own contract")

	// ErrVersionHashMismatch is returned by RecordVersion/SaveWithVersion when
	// a version number already recorded has a DIFFERENT content_hash than the
	// one being written — a version number must never be reused for two
	// different contents (append-only history invariant, CD-CONTRACT-A3 review).
	ErrVersionHashMismatch = errors.New("contract: version already recorded with a different content_hash")

	// ErrNotContractOwner is returned when a workspace other than
	// Contract.OwnerWorkspaceID attempts to register a new version — only the
	// owner may evolve a contract (CD-CONTRACT-B1 review).
	ErrNotContractOwner = errors.New("contract: only the owner workspace may register a new version")

	// ErrEmptyContent is returned when Register is called with empty content —
	// distinct from ErrEmptyContentHash, which guards the domain constructor;
	// this guards the application-layer entry point before hashing runs (a
	// real hash function would happily hash "" into a non-empty string,
	// masking the mistake, CD-CONTRACT-B1 review).
	ErrEmptyContent = errors.New("contract: content must not be empty")
)
