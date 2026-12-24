package kanban

import (
	"testing"
	"time"
)

// CD-SPRINT-VALUE-BINDING: NewCard defaults Origin to planned.
func TestNewCard_DefaultsToOriginPlanned(t *testing.T) {
	c, err := NewCard("CD-1", "", "Title", "desc", PriorityHigh, time.Now(), nil)
	if err != nil {
		t.Fatalf("NewCard: %v", err)
	}
	if c.Origin != OriginPlanned {
		t.Errorf("Origin = %q, want %q", c.Origin, OriginPlanned)
	}
}

