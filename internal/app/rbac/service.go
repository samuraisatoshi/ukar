package rbac

import (
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
)

// PolicyStore is the app-layer view of the domain port. Kept here to avoid
// the app layer depending on the infra package directly (DIP).
type PolicyStore = rbac.PolicyStore

// IdentityProvider is the app-layer alias for the domain port.
type IdentityProvider = rbac.IdentityProvider

// RbacService implements all four RBAC management use cases.
// It depends only on domain/rbac interfaces — zero infra imports.
type RbacService struct {
	store    PolicyStore
	identity IdentityProvider
	engine   rbac.PolicyEngine
}

// NewRbacService constructs an RbacService.
// store and identity must be non-nil; both are validated at construction time
// so callers receive an immediate, descriptive error rather than a nil-deref later.
func NewRbacService(store PolicyStore, identity IdentityProvider) (*RbacService, error) {
	if store == nil {
		return nil, fmt.Errorf("rbac: PolicyStore must not be nil")
	}
	if identity == nil {
		return nil, fmt.Errorf("rbac: IdentityProvider must not be nil")
	}
	return &RbacService{
		store:    store,
		identity: identity,
		engine:   rbac.NewPolicyEngine(),
	}, nil
}

// Show returns the current policy and cache metadata.
func (s *RbacService) Show() (rbac.PolicyShowResult, error) {
	policy, err := s.store.FetchPolicy()
	if err != nil {
		return rbac.PolicyShowResult{}, fmt.Errorf("rbac show: %w", err)
	}
	return rbac.PolicyShowResult{Policy: policy}, nil
}

// Audit resolves the caller's identity and computes the effective role + denied tools.
// Fail-closed: if no role matches (RbacDecisionError), returns effectiveRole=nil with
// all tools marked denied.
func (s *RbacService) Audit() (rbac.PolicyAuditResult, error) {
	identity, err := s.identity.ResolveIdentity()
	if err != nil {
		return rbac.PolicyAuditResult{}, fmt.Errorf("rbac audit: resolve identity: %w", err)
	}

	policy, err := s.store.FetchPolicy()
	if err != nil {
		return rbac.PolicyAuditResult{}, fmt.Errorf("rbac audit: fetch policy: %w", err)
	}

	dec, decErr := s.engine.Decide(identity, policy)
	if decErr != nil {
		var rbacErr *rbac.RbacDecisionError
		if errors.As(decErr, &rbacErr) {
			// Fail-closed: surface all tools as denied.
			allTools := policy.AllToolNames()
			return rbac.PolicyAuditResult{
				UPN:          identity.UPN,
				Groups:       identity.Groups,
				EffectiveRole: nil,
				DeniedTools:  allTools,
				AllowedCount: 0,
			}, nil
		}
		return rbac.PolicyAuditResult{}, fmt.Errorf("rbac audit: decide: %w", decErr)
	}

	allCount := len(policy.AllToolNames())
	allowedCount := allCount - len(dec.DeniedTools)
	if allowedCount < 0 {
		allowedCount = 0
	}
	role := dec.Role
	return rbac.PolicyAuditResult{
		UPN:          identity.UPN,
		Groups:       identity.Groups,
		EffectiveRole: &role,
		DeniedTools:  dec.DeniedTools,
		AllowedCount: allowedCount,
	}, nil
}

// Validate performs schema + semantic cross-reference checks on the current policy.
// Cross-reference: every AllowedToolGroups/DeniedToolGroups ref must exist in ToolGroups.
func (s *RbacService) Validate() (rbac.PolicyValidateResult, error) {
	policy, err := s.store.FetchPolicy()
	if err != nil {
		return rbac.PolicyValidateResult{}, fmt.Errorf("rbac validate: %w", err)
	}

	var errs []string
	groupMap := policy.ToolGroupMap()

	for _, role := range policy.Roles {
		for _, ref := range role.AllowedToolGroups {
			if _, ok := groupMap[ref]; !ok {
				errs = append(errs, fmt.Sprintf("role %q: allowedToolGroup %q not found in toolGroups", role.Name, ref))
			}
		}
		for _, ref := range role.DeniedToolGroups {
			if _, ok := groupMap[ref]; !ok {
				errs = append(errs, fmt.Sprintf("role %q: deniedToolGroup %q not found in toolGroups", role.Name, ref))
			}
		}
	}

	if policy.DefaultAction != rbac.DefaultAllow && policy.DefaultAction != rbac.DefaultDeny {
		errs = append(errs, fmt.Sprintf("defaultAction %q is invalid; must be \"allow\" or \"deny\"", policy.DefaultAction))
	}

	return rbac.PolicyValidateResult{
		Valid:  len(errs) == 0,
		Errors: errs,
	}, nil
}

// Update validates newContent locally, then persists it via PolicyStore.Update
// which creates a PR via ADO REST.
func (s *RbacService) Update(newContent, description string) (rbac.PolicyUpdateResult, error) {
	if newContent == "" {
		return rbac.PolicyUpdateResult{}, fmt.Errorf("rbac update: newContent must not be empty")
	}
	if description == "" {
		return rbac.PolicyUpdateResult{}, fmt.Errorf("rbac update: description must not be empty")
	}

	prURL, prID, err := s.store.Update(newContent, description)
	if err != nil {
		return rbac.PolicyUpdateResult{}, fmt.Errorf("rbac update: %w", err)
	}
	return rbac.PolicyUpdateResult{PrURL: prURL, PrID: prID}, nil
}
