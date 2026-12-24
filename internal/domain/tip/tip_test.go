package tip_test

import (
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/tip"
)

func TestNewTip_Valid(t *testing.T) {
	t.Parallel()
	got, err := tip.NewTip("ws-001", "Keep domain logic free of infrastructure concerns.", tip.CategoryFunctional)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got.ID == "" {
		t.Error("expected non-empty ID")
	}
	if got.WorkspaceID != "ws-001" {
		t.Errorf("unexpected WorkspaceID %q", got.WorkspaceID)
	}
	if got.Category != tip.CategoryFunctional {
		t.Errorf("unexpected Category %q", got.Category)
	}
	if got.CreatedAt.IsZero() {
		t.Error("expected non-zero CreatedAt")
	}
}

func TestNewTip_ErrContentTooLong(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 501)
	_, err := tip.NewTip("ws-001", long, tip.CategoryDecisional)
	if err == nil {
		t.Fatal("expected ErrContentTooLong, got nil")
	}
	if err != tip.ErrContentTooLong {
		t.Errorf("expected ErrContentTooLong, got %v", err)
	}
}

// TestNewTip_ExactLimit verifies that exactly 500 rune content is accepted.
func TestNewTip_ExactLimit(t *testing.T) {
	t.Parallel()
	exact := strings.Repeat("b", 500)
	_, err := tip.NewTip("ws-002", exact, tip.CategoryOperational)
	if err != nil {
		t.Fatalf("expected no error at 500 chars, got %v", err)
	}
}

// TestContentHash_Deterministic confirms that ContentHash returns the same value
// for two tips with identical content, and differs for different content.
func TestContentHash_Deterministic(t *testing.T) {
	t.Parallel()
	content := "deterministic content"
	a, _ := tip.NewTip("ws-003", content, tip.CategoryFunctional)
	b, _ := tip.NewTip("ws-003", content, tip.CategoryFunctional)
	if a.ContentHash() != b.ContentHash() {
		t.Errorf("ContentHash mismatch: %q vs %q", a.ContentHash(), b.ContentHash())
	}
	c, _ := tip.NewTip("ws-003", "different content", tip.CategoryFunctional)
	if a.ContentHash() == c.ContentHash() {
		t.Error("expected different ContentHash for different content")
	}
}
