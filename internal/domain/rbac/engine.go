package rbac

import "slices"

// RbacRoleOrder defines the restrictiveness ordering: index 0 = most restrictive.
// When a user belongs to multiple roles, the most restrictive one wins.
var RbacRoleOrder = []string{
	"ReadOnly",
	"Analyst",
	"Developer",
	"DBA",
	"CloudOps",
	"DevOpsPrivileged",
	"InfraAdmin",
	"Auditor",
}

const dryRunGroup = "Ukar-Role-DryRun"

// PolicyEngine evaluates RBAC decisions. It is a pure, stateless function
// object — no I/O, no side effects, trivially testable.
type PolicyEngine struct{}

// NewPolicyEngine constructs a PolicyEngine.
func NewPolicyEngine() PolicyEngine { return PolicyEngine{} }

// Decide computes the RBAC decision for identity against policy.
//
// Invariants:
//   - DryRun bypass: if identity.Groups contains dryRunGroup, returns DryRun decision immediately.
//   - Fail-closed: if no role matches, returns RbacDecisionError (access denied).
//   - Least privilege: multiple matching roles → selects the one with the lowest RbacRoleOrder index.
func (e PolicyEngine) Decide(identity RbacIdentity, policy RbacPolicy) (RbacDecision, error) {
	// DryRun bypass.
	if slices.Contains(identity.Groups, dryRunGroup) {
		return RbacDecision{Role: "DryRun", DeniedTools: nil, IsDryRun: true}, nil
	}

	// Find matching roles.
	matched := e.matchingRoles(identity, policy.Roles)
	if len(matched) == 0 {
		return RbacDecision{}, &RbacDecisionError{
			Message: "rbac: access denied — no role matched for identity " + identity.UPN,
		}
	}

	// Select the most restrictive role.
	effective := e.selectMostRestrictive(matched)

	// Compute denied tools.
	denied := e.computeDeniedTools(effective, policy)

	return RbacDecision{
		Role:        effective.Name,
		DeniedTools: denied,
		IsDryRun:    false,
	}, nil
}

func (e PolicyEngine) matchingRoles(identity RbacIdentity, roles []RbacRoleDefinition) []RbacRoleDefinition {
	var matched []RbacRoleDefinition
	for _, role := range roles {
		for _, adGroup := range role.AdGroups {
			if slices.Contains(identity.Groups, adGroup) {
				matched = append(matched, role)
				break
			}
		}
	}
	return matched
}

func (e PolicyEngine) selectMostRestrictive(roles []RbacRoleDefinition) RbacRoleDefinition {
	best := roles[0]
	bestIdx := e.roleIndex(best.Name)
	for _, r := range roles[1:] {
		idx := e.roleIndex(r.Name)
		if idx < bestIdx {
			best = r
			bestIdx = idx
		}
	}
	return best
}

// roleIndex returns the position of name in RbacRoleOrder.
// Unknown roles get index = len(RbacRoleOrder), i.e. least restrictive.
func (e PolicyEngine) roleIndex(name string) int {
	idx := slices.Index(RbacRoleOrder, name)
	if idx < 0 {
		return len(RbacRoleOrder)
	}
	return idx
}

func (e PolicyEngine) computeDeniedTools(role RbacRoleDefinition, policy RbacPolicy) []string {
	groupMap := policy.ToolGroupMap()
	allTools := policy.AllToolNames()

	allowed := make(map[string]struct{})
	for _, gName := range role.AllowedToolGroups {
		if tg, ok := groupMap[gName]; ok {
			for _, t := range tg.Tools {
				allowed[t] = struct{}{}
			}
		}
	}

	explicitlyDenied := make(map[string]struct{})
	for _, gName := range role.DeniedToolGroups {
		if tg, ok := groupMap[gName]; ok {
			for _, t := range tg.Tools {
				explicitlyDenied[t] = struct{}{}
			}
		}
	}

	var denied []string
	if policy.DefaultAction == DefaultDeny {
		// deny all except allowed, plus explicitly denied
		for _, t := range allTools {
			if _, isAllowed := allowed[t]; !isAllowed {
				denied = append(denied, t)
				continue
			}
			if _, isDenied := explicitlyDenied[t]; isDenied {
				denied = append(denied, t)
			}
		}
	} else {
		// allow by default — only return explicitly denied
		for _, t := range allTools {
			if _, isDenied := explicitlyDenied[t]; isDenied {
				denied = append(denied, t)
			}
		}
	}
	return denied
}
