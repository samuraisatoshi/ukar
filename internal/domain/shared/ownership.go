package shared

import (
	"errors"
	"time"
)

// DelegationGrant is one audit record of a write-delegation grant or revoke
// (Decision D, 2026-08-29). Kept separate from the DelegatedWriters membership
// list (T01) so the membership check stays a cheap slice scan while the full
// history — who granted it, why, and when it was revoked — is preserved for
// audit even after DelegatedWriters no longer lists the workspace.
type DelegationGrant struct {
	Workspace     string     `json:"workspace"`
	GrantedBy     string     `json:"granted_by"`
	Justification string     `json:"justification"`
	GrantedAt     time.Time  `json:"granted_at"`
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
}

// Ownership-related sentinel errors (EP-117).
var (
	// ErrOwnerRequired is returned when a shared config carries no owner workspace.
	ErrOwnerRequired = errors.New("shared: owner_workspace_id is required")
	// ErrPlatformOwnerMismatch is returned when a platform-owned config is not
	// owned by the orchestrator that stores it.
	ErrPlatformOwnerMismatch = errors.New("shared: platform-owned config must be owned by the orchestrator")

	// ErrForbidden marks an ownership/authority denial raised outside the HTTP
	// layer (composition-root adapters). HTTP maps it to 403.
	ErrForbidden = errors.New("shared: forbidden")
)

// Ownership captures EP-117 shared-governance markers for a config that is stored
// at an orchestrator workspace but authored by a component:
//
//   - OwnerWorkspaceID: the single workspace responsible for authoring and
//     administering the config (write-authoritative). For a platform-owned config
//     this is the orchestrator itself.
//   - Consumers: component workspaces that depend on the config. The owner may be
//     listed here too when it also consumes its own config.
//   - PlatformOwned: true when the config is common to all components with no single
//     natural owner (e.g. a shared VPC or GCP project); the orchestrator owns it.
//
// The struct is embedded into domain aggregates (deploy.Manifest, iac.ConfigKey);
// its json tags keep the persisted shape flat and snake_case.
type Ownership struct {
	OwnerWorkspaceID string   `json:"owner_workspace_id,omitempty"`
	Consumers        []string `json:"consumers,omitempty"`
	PlatformOwned    bool     `json:"platform_owned,omitempty"`

	// DelegatedWriters lists workspaces explicitly granted write access by a
	// human (Decision D, 2026-08-29) despite not being the owner — the ONLY
	// exception to the EP-117 hard-block (CanWrite). Never set by an agent or
	// by ownership hierarchy alone: only deploy.manifest-set-write-delegation
	// writes this field, and that handler refuses any call without
	// by_human=true. See deployhttp.authzManifestSvc.SetWriteDelegation.
	DelegatedWriters []string `json:"delegated_writers,omitempty"`

	// DelegationAudit is the append-only audit trail behind DelegatedWriters
	// (post-review fix, 2026-08-29): who granted each delegation, why, and
	// when — and, once revoked, when. DelegatedWriters alone answers "can this
	// workspace write right now"; this answers "who authorized that, and when"
	// for compliance review. Entries are never deleted, only marked RevokedAt.
	DelegationAudit []DelegationGrant `json:"delegation_audit,omitempty"`
}

// Validate checks the ownership markers against the governance (orchestrator)
// workspace that stores the config. Owner is mandatory; a platform-owned config
// must be owned by the orchestrator itself.
func (o Ownership) Validate(governanceWorkspaceID string) error {
	if o.OwnerWorkspaceID == "" {
		return ErrOwnerRequired
	}
	if o.PlatformOwned && o.OwnerWorkspaceID != governanceWorkspaceID {
		return ErrPlatformOwnerMismatch
	}
	return nil
}

// IsConsumer reports whether wsID is listed as a consumer of the config.
func (o Ownership) IsConsumer(wsID string) bool {
	for _, c := range o.Consumers {
		if c == wsID {
			return true
		}
	}
	return false
}

// CanRead reports whether wsID may read the config. A platform-owned config is
// common to every component and readable by all. An unowned (legacy) config is
// open. Otherwise: the owner, any listed consumer, the orchestrator that
// stores it (governanceWorkspaceID), or a delegated writer (post-review fix,
// 2026-08-29 — write implies read: a delegated writer must be able to Get the
// manifest it was authorized to mutate, or every mutation handler that reads
// before writing 403s it despite CanWrite allowing the write).
func (o Ownership) CanRead(wsID, governanceWorkspaceID string) bool {
	if o.PlatformOwned || o.OwnerWorkspaceID == "" {
		return true
	}
	return wsID == o.OwnerWorkspaceID || wsID == governanceWorkspaceID || o.IsConsumer(wsID) || o.IsDelegatedWriter(wsID)
}

// CanWrite reports whether wsID may mutate the config: its owner, or a
// workspace explicitly granted delegated write access (Decision D — see
// DelegatedWriters). EP-117 hard-block otherwise; authorship is not granted
// to the orchestrator by storage alone, and is never granted by hierarchy.
func (o Ownership) CanWrite(wsID string) bool {
	if o.OwnerWorkspaceID != "" && wsID == o.OwnerWorkspaceID {
		return true
	}
	return o.IsDelegatedWriter(wsID)
}

// IsDelegatedWriter reports whether wsID has been explicitly granted
// delegated write access (Decision D).
func (o Ownership) IsDelegatedWriter(wsID string) bool {
	for _, d := range o.DelegatedWriters {
		if d == wsID {
			return true
		}
	}
	return false
}

// WithDelegatedWriter returns a copy of o with wsID added to DelegatedWriters.
// Idempotent: appending an already-present wsID is a no-op (dedup-safe).
func (o Ownership) WithDelegatedWriter(wsID string) Ownership {
	if o.IsDelegatedWriter(wsID) {
		return o
	}
	o.DelegatedWriters = append(append([]string{}, o.DelegatedWriters...), wsID)
	return o
}

// WithoutDelegatedWriter returns a copy of o with wsID removed from
// DelegatedWriters (revocation). A no-op if wsID was never delegated.
func (o Ownership) WithoutDelegatedWriter(wsID string) Ownership {
	if !o.IsDelegatedWriter(wsID) {
		return o
	}
	out := make([]string, 0, len(o.DelegatedWriters))
	for _, d := range o.DelegatedWriters {
		if d != wsID {
			out = append(out, d)
		}
	}
	o.DelegatedWriters = out
	return o
}

// WithDelegationRecord appends a DelegationGrant audit entry (post-review fix,
// 2026-08-29). Called alongside WithDelegatedWriter — kept as a separate method
// so the plain membership helper (and its existing tests) stay unaffected.
func (o Ownership) WithDelegationRecord(workspace, grantedBy, justification string, at time.Time) Ownership {
	o.DelegationAudit = append(append([]DelegationGrant{}, o.DelegationAudit...), DelegationGrant{
		Workspace:     workspace,
		GrantedBy:     grantedBy,
		Justification: justification,
		GrantedAt:     at,
	})
	return o
}

// WithDelegationRevokeRecord marks EVERY open (non-revoked) DelegationGrant for
// workspace as revoked at `at`. A no-op if no such open grant exists. Closes
// ALL open records, not just the most recent one (post-review fix, 2026-08-29
// — NOVO-3): a workspace can be granted more than once (e.g. a renewal) before
// ever being revoked, leaving >1 open record; revoking must not leave any of
// them open, or the audit trail would contradict CanWrite()==false.
func (o Ownership) WithDelegationRevokeRecord(workspace string, at time.Time) Ownership {
	out := append([]DelegationGrant{}, o.DelegationAudit...)
	for i := range out {
		if out[i].Workspace == workspace && out[i].RevokedAt == nil {
			t := at
			out[i].RevokedAt = &t
		}
	}
	o.DelegationAudit = out
	return o
}
