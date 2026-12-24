package cardtask

import (
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

// defaultAllowedTools used to hardcode "mcp__ukar-kanban__workspace-bash", a
// tool name that doesn't exist — the real bash tool is registered under the
// ukar-system profile. Every CardTask decomposed without explicit
// allowed_tools inherited the broken name (CD-CARDTASK-DECOMPOSE-FIX-WORKSPACE-BASH-TOOLNAME).
func TestDefaultAllowedToolsUsesRealBashToolName(t *testing.T) {
	for _, unitType := range []domain.UnitType{domain.UnitAggregate, domain.UnitClass, domain.UnitInterface} {
		tools := defaultAllowedTools(unitType)

		found := false
		for _, tool := range tools {
			if tool == "mcp__ukar-kanban__workspace-bash" {
				t.Fatalf("unit type %v: defaultAllowedTools still returns the nonexistent tool mcp__ukar-kanban__workspace-bash", unitType)
			}
			if tool == "mcp__ukar-system__system_bash" {
				found = true
			}
		}
		if !found {
			t.Fatalf("unit type %v: defaultAllowedTools does not include mcp__ukar-system__system_bash", unitType)
		}
	}
}
