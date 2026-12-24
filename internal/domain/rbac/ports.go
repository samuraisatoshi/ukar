package rbac

// PolicyStore is the domain port for reading and persisting the RBAC policy.
// Implemented by infrastructure adapters (e.g. filesystem + ADO REST API).
type PolicyStore interface {
	// FetchPolicy retrieves the current policy. Fail-fast when remote is
	// unreachable and no local cache exists.
	FetchPolicy() (RbacPolicy, error)

	// Update persists newContent (full YAML) by creating a PR via ADO REST.
	// Returns the PR URL and numeric ID on success.
	Update(newContent, description string) (prURL string, prID int, err error)
}

// PolicyShowResult is returned by ShowUseCase.
type PolicyShowResult struct {
	Policy   RbacPolicy
	SHA      string // commit SHA of the cached policy; empty if unknown
	CachedAt int64  // unix ms of last successful fetch; 0 if unknown
}

// PolicyManagement is the domain port for the management use cases.
// Implemented by the app layer and consumed by the HTTP handlers.
type PolicyManagement interface {
	Show() (PolicyShowResult, error)
	Audit() (PolicyAuditResult, error)
	Validate() (PolicyValidateResult, error)
	Update(newContent, description string) (PolicyUpdateResult, error)
}

// PolicyAuditResult is returned by AuditUseCase.
type PolicyAuditResult struct {
	UPN          string
	Groups       []string
	EffectiveRole *string // nil = fail-closed, no match
	DeniedTools  []string
	AllowedCount int
}

// PolicyValidateResult is returned by ValidateUseCase.
type PolicyValidateResult struct {
	Valid  bool
	Errors []string
}

// PolicyUpdateResult is returned by UpdateUseCase.
type PolicyUpdateResult struct {
	PrURL string
	PrID  int
}
