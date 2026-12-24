// Tests for CD-GROOMING-GATE-SCOPE-OPTIONAL: IsGroomed/ReadyForDoing must
// accept a scope doc OR a sufficiently rich description (>= 280 chars),
// never neither, always requiring >= MinCriteria criteria.
package kanban_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func longDescription(n int) string {
	return strings.Repeat("x", n)
}

func TestIsGroomed_TableDriven(t *testing.T) {
	twoCriteria := []kanban.Criterion{{Description: "AC1"}, {Description: "AC2"}}

	tests := []struct {
		name        string
		scopeDoc    string
		description string
		criteria    []kanban.Criterion
		want        bool
	}{
		{"no doc + rich description (>=280) + 2 criteria: groomed", "", longDescription(280), twoCriteria, true},
		{"no doc + rich description well above 280 + 2 criteria: groomed", "", longDescription(500), twoCriteria, true},
		{"no doc + short description + 2 criteria: not groomed", "", longDescription(279), twoCriteria, false},
		{"no doc + empty description + 2 criteria: not groomed", "", "", twoCriteria, false},
		{"scope doc + short description + 2 criteria: groomed (legacy compat)", "obsidian-vault/cards/CD-1.md", "short", twoCriteria, true},
		{"scope doc + empty description + 2 criteria: groomed (legacy compat)", "obsidian-vault/cards/CD-1.md", "", twoCriteria, true},
		{"scope doc + rich description + 1 criterion: not groomed (criteria floor)", "obsidian-vault/cards/CD-1.md", longDescription(500), []kanban.Criterion{{Description: "AC1"}}, false},
		{"no doc + rich description + 0 criteria: not groomed (criteria floor)", "", longDescription(500), nil, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := kanban.NewCard("CD-1", "", "t", tt.description, kanban.PriorityHigh, time.Now(), tt.criteria)
			if err != nil {
				t.Fatalf("NewCard: %v", err)
			}
			c.ScopeDoc = tt.scopeDoc
			if got := c.IsGroomed(); got != tt.want {
				t.Errorf("IsGroomed() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestReadyForDoing_NoDocRichDescription_Passes(t *testing.T) {
	c, err := kanban.NewCard("CD-2", "", "t", longDescription(280), kanban.PriorityHigh, time.Now(),
		[]kanban.Criterion{{Description: "AC1"}, {Description: "AC2"}})
	if err != nil {
		t.Fatalf("NewCard: %v", err)
	}
	c.SprintID = "SP-1"
	c.Agent = "dev"
	ok, err := c.ReadyForDoing()
	if !ok || err != nil {
		t.Fatalf("ReadyForDoing() = (%v, %v), want (true, nil)", ok, err)
	}
}

func TestReadyForDoing_NoDocShortDescription_BlocksWithNewMessage(t *testing.T) {
	c, err := kanban.NewCard("CD-3", "", "t", "too short", kanban.PriorityHigh, time.Now(),
		[]kanban.Criterion{{Description: "AC1"}, {Description: "AC2"}})
	if err != nil {
		t.Fatalf("NewCard: %v", err)
	}
	c.SprintID = "SP-1"
	c.Agent = "dev"
	ok, gotErr := c.ReadyForDoing()
	if ok {
		t.Fatal("ReadyForDoing() must not pass without a scope doc or a rich description")
	}
	if !errors.Is(gotErr, kanban.ErrNotGroomed) {
		t.Fatalf("want ErrNotGroomed, got %v", gotErr)
	}
	want := "kanban: card is not groomed (needs >= 2 criteria; enrich the card description (>= 280 chars) or attach a scope doc justified by the vault-ssot-policy)"
	if gotErr.Error() != want {
		t.Fatalf("error message = %q, want %q", gotErr.Error(), want)
	}
}

func TestReadyForDoing_WithScopeDoc_StillPasses(t *testing.T) {
	// Legacy compat: a scope doc alone (short/no description) must still
	// satisfy the grooming gate exactly as before this change.
	c, err := kanban.NewCard("CD-4", "", "t", "[[d]]", kanban.PriorityHigh, time.Now(),
		[]kanban.Criterion{{Description: "AC1"}, {Description: "AC2"}})
	if err != nil {
		t.Fatalf("NewCard: %v", err)
	}
	c.ScopeDoc = "obsidian-vault/cards/CD-4.md"
	c.SprintID = "SP-1"
	c.Agent = "dev"
	ok, err := c.ReadyForDoing()
	if !ok || err != nil {
		t.Fatalf("ReadyForDoing() = (%v, %v), want (true, nil)", ok, err)
	}
}
