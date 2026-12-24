// cardTaskErr mapping tests (CD-CARDTASK-DECOMPOSE-500).
package kbhttp

import (
	"fmt"
	"net/http"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

func TestCardTaskErr_Duplicate409(t *testing.T) {
	if got := cardTaskErr(domain.ErrDuplicate); got != http.StatusConflict {
		t.Fatalf("ErrDuplicate must map to 409, got %d", got)
	}
	wrapped := fmt.Errorf("cardtask.decompose: save CT-1: %w", fmt.Errorf("cardtask.pg: insert task: %w", domain.ErrDuplicate))
	if got := cardTaskErr(wrapped); got != http.StatusConflict {
		t.Fatalf("wrapped ErrDuplicate must map to 409, got %d", got)
	}
}

func TestCardTaskErr_InvalidTransition422(t *testing.T) {
	wrapped := fmt.Errorf("validate: task CT-1 is draft — must be doing: %w", domain.ErrInvalidTransition)
	if got := cardTaskErr(wrapped); got != http.StatusUnprocessableEntity {
		t.Fatalf("wrapped ErrInvalidTransition must map to 422, got %d", got)
	}
}

func TestCardTaskErr_NonAtomicUnit422(t *testing.T) {
	wrapped := fmt.Errorf("cardtask.create: contract CT-1: %w", domain.ErrNonAtomicUnit)
	if got := cardTaskErr(wrapped); got != http.StatusUnprocessableEntity {
		t.Fatalf("wrapped ErrNonAtomicUnit must map to 422, got %d", got)
	}
}
