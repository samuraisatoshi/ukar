package rbac_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
)

var testPolicy = rbac.RbacPolicy{
	Version:       "1.0",
	DefaultAction: rbac.DefaultDeny,
	ToolGroups: []rbac.RbacToolGroup{
		{Name: "kanban", Tools: []string{"kanban.card-get", "kanban.card-move"}},
		{Name: "infra",  Tools: []string{"iac.apply", "deploy.promote"}},
	},
	Roles: []rbac.RbacRoleDefinition{
		{
			Name:              "Developer",
			AdGroups:          []string{"Ukar-Role-Developer"},
			AllowedToolGroups: []string{"kanban"},
			DeniedToolGroups:  []string{},
		},
		{
			Name:              "InfraAdmin",
			AdGroups:          []string{"Ukar-Role-InfraAdmin"},
			AllowedToolGroups: []string{"kanban", "infra"},
			DeniedToolGroups:  []string{},
		},
	},
}

func engine() rbac.PolicyEngine { return rbac.NewPolicyEngine() }

// Test 1: Allow — Developer has kanban tools allowed; infra tools denied (defaultDeny).
func TestDecide_Allow(t *testing.T) {
	identity := rbac.RbacIdentity{UPN: "dev@example.com", Groups: []string{"Ukar-Role-Developer"}}
	dec, err := engine().Decide(identity, testPolicy)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dec.Role != "Developer" {
		t.Errorf("want role Developer, got %s", dec.Role)
	}
	// infra tools must be denied (not in allowedGroups, default=deny)
	denied := map[string]bool{}
	for _, d := range dec.DeniedTools {
		denied[d] = true
	}
	if !denied["iac.apply"] {
		t.Error("want iac.apply denied for Developer")
	}
	if denied["kanban.card-get"] {
		t.Error("want kanban.card-get allowed for Developer")
	}
}

// Test 2: Deny — unknown group → fail-closed.
func TestDecide_Deny_NoMatch(t *testing.T) {
	identity := rbac.RbacIdentity{UPN: "stranger@example.com", Groups: []string{"Ukar-Role-Unknown"}}
	_, err := engine().Decide(identity, testPolicy)
	if err == nil {
		t.Fatal("expected RbacDecisionError, got nil")
	}
	if _, ok := err.(*rbac.RbacDecisionError); !ok {
		t.Fatalf("want *RbacDecisionError, got %T", err)
	}
}

// Test 3: DefaultAction allow — explicit deny only.
func TestDecide_DefaultAction_Allow(t *testing.T) {
	policy := testPolicy
	policy.DefaultAction = rbac.DefaultAllow
	identity := rbac.RbacIdentity{UPN: "dev@example.com", Groups: []string{"Ukar-Role-Developer"}}
	dec, err := engine().Decide(identity, policy)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// With defaultAllow and no deniedToolGroups, nothing should be denied.
	if len(dec.DeniedTools) != 0 {
		t.Errorf("want 0 denied tools with defaultAllow, got %v", dec.DeniedTools)
	}
}

// Test 4: DryRun bypass — dryrun group skips all role matching.
func TestDecide_DryRun(t *testing.T) {
	identity := rbac.RbacIdentity{
		UPN:    "qa@example.com",
		Groups: []string{"Ukar-Role-DryRun"},
	}
	dec, err := engine().Decide(identity, testPolicy)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dec.IsDryRun {
		t.Error("want IsDryRun=true")
	}
	if dec.Role != "DryRun" {
		t.Errorf("want role DryRun, got %s", dec.Role)
	}
	if len(dec.DeniedTools) != 0 {
		t.Errorf("want 0 denied tools in dryrun, got %v", dec.DeniedTools)
	}
}

// Test 5: Least-privilege — Developer + InfraAdmin → Developer (more restrictive).
func TestDecide_LeastPrivilege(t *testing.T) {
	identity := rbac.RbacIdentity{
		UPN:    "both@example.com",
		Groups: []string{"Ukar-Role-Developer", "Ukar-Role-InfraAdmin"},
	}
	dec, err := engine().Decide(identity, testPolicy)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dec.Role != "Developer" {
		t.Errorf("want Developer (more restrictive), got %s", dec.Role)
	}
}

// Test 6: ToolGroup resolution — toolGroup names resolve to tool lists.
func TestDecide_ToolGroupResolution(t *testing.T) {
	identity := rbac.RbacIdentity{UPN: "admin@example.com", Groups: []string{"Ukar-Role-InfraAdmin"}}
	dec, err := engine().Decide(identity, testPolicy)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// InfraAdmin has both kanban and infra allowed → no denied tools with defaultDeny
	if len(dec.DeniedTools) != 0 {
		t.Errorf("InfraAdmin should have no denied tools, got %v", dec.DeniedTools)
	}
}
