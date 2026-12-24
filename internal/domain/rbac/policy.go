package rbac

// DefaultAction is the policy default when no toolGroup rule matches.
type DefaultAction string

const (
	DefaultAllow DefaultAction = "allow"
	DefaultDeny  DefaultAction = "deny"
)

// RbacToolGroup is a named set of MCP tool names.
type RbacToolGroup struct {
	Name  string
	Tools []string
}

// RbacRoleDefinition maps AD groups to allowed/denied tool groups.
type RbacRoleDefinition struct {
	Name              string
	AdGroups          []string
	AllowedToolGroups []string
	DeniedToolGroups  []string
}

// RbacPolicy is the aggregate root — loaded from rbac-policy.yaml.
//
// INV-1: all AllowedToolGroups/DeniedToolGroups refs must exist in ToolGroups.
// INV-2: DefaultAction must be "allow" or "deny".
type RbacPolicy struct {
	Version       string
	DefaultAction DefaultAction
	Roles         []RbacRoleDefinition
	ToolGroups    []RbacToolGroup
}

// ToolGroupMap builds a lookup from group name → RbacToolGroup.
func (p RbacPolicy) ToolGroupMap() map[string]RbacToolGroup {
	m := make(map[string]RbacToolGroup, len(p.ToolGroups))
	for _, tg := range p.ToolGroups {
		m[tg.Name] = tg
	}
	return m
}

// AllToolNames returns the union of all tools across all groups.
func (p RbacPolicy) AllToolNames() []string {
	seen := make(map[string]struct{})
	var out []string
	for _, tg := range p.ToolGroups {
		for _, t := range tg.Tools {
			if _, ok := seen[t]; !ok {
				seen[t] = struct{}{}
				out = append(out, t)
			}
		}
	}
	return out
}
