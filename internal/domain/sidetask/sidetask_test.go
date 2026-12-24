package sidetask_test

import (
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/sidetask"
)

// ── helpers ──────────────────────────────────────────────────────────────────

func validOperational() *sidetask.SideTask {
	return &sidetask.SideTask{
		WorkspaceID:     "ws-test",
		Title:           "RAG reindex after vault migration",
		Category:        sidetask.CategoryOperational,
		Reason:          "vault contents changed after CD-969",
		Action:          "call rag_vault-reindex with full=true",
		ExpectedOutcome: "index updated, no 404s on rag_search",
		Status:          sidetask.StatusOpen,
		CreatedAt:       time.Now().UTC(),
	}
}

func validDecisionLog() *sidetask.SideTask {
	t := validOperational()
	t.Category = sidetask.CategoryConfig
	t.Decision = "use -mod=mod to bypass stale vendor/modules.txt"
	return t
}

// ── Validate ─────────────────────────────────────────────────────────────────

func TestValidate_OperationalDecisionOptional(t *testing.T) {
	task := validOperational()
	task.Decision = ""
	if err := sidetask.Validate(task); err != nil {
		t.Fatalf("expected nil for operational without decision, got: %v", err)
	}
}

func TestValidate_NonOperationalDecisionRequired(t *testing.T) {
	task := validDecisionLog()
	task.Decision = ""
	if !errors.Is(sidetask.Validate(task), sidetask.ErrEmptyDecision) {
		t.Fatal("expected ErrEmptyDecision for non-operational without decision")
	}
}

func TestValidate_TitleRequired(t *testing.T) {
	task := validOperational()
	task.Title = ""
	if !errors.Is(sidetask.Validate(task), sidetask.ErrEmptyTitle) {
		t.Fatal("expected ErrEmptyTitle")
	}
}

func TestValidate_ReasonRequired(t *testing.T) {
	task := validOperational()
	task.Reason = ""
	if !errors.Is(sidetask.Validate(task), sidetask.ErrEmptyReason) {
		t.Fatal("expected ErrEmptyReason")
	}
}

func TestValidate_ActionRequired(t *testing.T) {
	task := validOperational()
	task.Action = ""
	if !errors.Is(sidetask.Validate(task), sidetask.ErrEmptyAction) {
		t.Fatal("expected ErrEmptyAction")
	}
}

func TestValidate_ExpectedOutcomeRequired(t *testing.T) {
	task := validOperational()
	task.ExpectedOutcome = ""
	if !errors.Is(sidetask.Validate(task), sidetask.ErrEmptyExpectedOutcome) {
		t.Fatal("expected ErrEmptyExpectedOutcome")
	}
}

func TestValidate_InvalidCategory(t *testing.T) {
	task := validOperational()
	task.Category = sidetask.Category("unknown")
	if !errors.Is(sidetask.Validate(task), sidetask.ErrInvalidCategory) {
		t.Fatal("expected ErrInvalidCategory")
	}
}

func TestValidate_ProductDeliverableBlocked(t *testing.T) {
	task := validOperational()
	task.Title = "implement workspace isolation feature"
	if !errors.Is(sidetask.Validate(task), sidetask.ErrProductDeliverable) {
		t.Fatal("expected ErrProductDeliverable")
	}
}

func TestValidate_AllCategories(t *testing.T) {
	cats := []sidetask.Category{
		sidetask.CategoryGovernance,
		sidetask.CategoryMerge,
		sidetask.CategoryConfig,
		sidetask.CategoryDebug,
		sidetask.CategoryMemory,
		sidetask.CategoryOperational,
	}
	for _, c := range cats {
		task := validDecisionLog()
		task.Category = c
		if c == sidetask.CategoryOperational {
			task.Decision = ""
		}
		if err := sidetask.Validate(task); err != nil {
			t.Errorf("category %q: unexpected error: %v", c, err)
		}
	}
}

// ── ValidateClose ─────────────────────────────────────────────────────────────

func TestValidateClose_AcceptsCloseStatuses(t *testing.T) {
	cases := []struct {
		status  sidetask.Status
		outcome string
	}{
		{sidetask.StatusDone, "reindex completed successfully"},
		{sidetask.StatusAbandoned, "no longer needed after CD-969 rollback"},
		{sidetask.StatusFailed, "timeout after 60s — curl -m 60 insufficient"},
	}
	for _, tc := range cases {
		if err := sidetask.ValidateClose(tc.outcome, tc.status); err != nil {
			t.Errorf("status=%q: unexpected error: %v", tc.status, err)
		}
	}
}

func TestValidateClose_StatusOpenRejected(t *testing.T) {
	if !errors.Is(sidetask.ValidateClose("something", sidetask.StatusOpen), sidetask.ErrInvalidStatus) {
		t.Fatal("expected ErrInvalidStatus for close with status=open")
	}
}

func TestValidateClose_EmptyActualOutcomeRejected(t *testing.T) {
	if !errors.Is(sidetask.ValidateClose("", sidetask.StatusDone), sidetask.ErrEmptyActualOutcome) {
		t.Fatal("expected ErrEmptyActualOutcome when outcome is empty")
	}
}

func TestValidateClose_WhitespaceOutcomeRejected(t *testing.T) {
	if !errors.Is(sidetask.ValidateClose("   ", sidetask.StatusDone), sidetask.ErrEmptyActualOutcome) {
		t.Fatal("expected ErrEmptyActualOutcome when outcome is whitespace only")
	}
}

// ── IsProductDeliverable ──────────────────────────────────────────────────────

func TestIsProductDeliverable_Blocked(t *testing.T) {
	blocked := []string{
		"implement workspace isolation",
		"Develop new auth flow",
		"feat: add oauth provider",
		"Feature: dark mode",
		"create feature X",
		"build feature Y",
		"add feature Z",
	}
	for _, title := range blocked {
		if !sidetask.IsProductDeliverable(title) {
			t.Errorf("expected IsProductDeliverable=true for %q", title)
		}
	}
}

func TestIsProductDeliverable_Allowed(t *testing.T) {
	allowed := []string{
		"RAG reindex after migration",
		"reset domain map",
		"debug vault timeout",
		"governance review before sprint",
		"merge dev into staging",
		"config update for embeddings",
	}
	for _, title := range allowed {
		if sidetask.IsProductDeliverable(title) {
			t.Errorf("expected IsProductDeliverable=false for %q", title)
		}
	}
}
