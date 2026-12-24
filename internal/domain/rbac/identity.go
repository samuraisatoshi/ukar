package rbac

// RbacIdentity holds the resolved caller's principal and group membership.
// This is the consumer-owned port (ISP) — rbac defines its own minimal
// interface rather than depending on an auth package type.
type RbacIdentity struct {
	UPN    string   // user principal name, e.g. user@tenant.com
	Email  string   // primary email (may equal UPN)
	Groups []string // transitive AD group displayNames
}

// IdentityProvider is the domain port for resolving the caller's identity.
// Implemented by infrastructure adapters (e.g. AzureAD via az-cli).
// Fail-fast: must return a non-nil error when credentials are absent or
// identity resolution fails — never return a zero-value identity silently.
type IdentityProvider interface {
	ResolveIdentity() (RbacIdentity, error)
}
