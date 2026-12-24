package workspace

import "testing"

func TestGovernanceScope(t *testing.T) {
	cases := []struct {
		name   string
		wsType WorkspaceType
		parent string
		self   string
		want   string
	}{
		{"component with parent → orchestrator", TypeComponent, "ORCH", "COMP", "ORCH"},
		{"component without parent → self", TypeComponent, "", "COMP", "COMP"},
		{"standalone → self", TypeStandalone, "", "WS", "WS"},
		{"orchestrator → self (ignores parent)", TypeOrchestrator, "PARENT", "ORCH", "ORCH"},
		{"empty type → self", WorkspaceType(""), "PARENT", "WS", "WS"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := GovernanceScope(tc.wsType, tc.parent, tc.self); got != tc.want {
				t.Fatalf("GovernanceScope(%q,%q,%q) = %q, want %q", tc.wsType, tc.parent, tc.self, got, tc.want)
			}
		})
	}
}
