package kanban

import (
	"errors"
	"testing"
	"time"
)

func baseCard() Card {
	c, _ := NewCard("CD-1", "", "Title", "desc", PriorityHigh, time.Now(), []Criterion{
		{Description: "AC zero"},
		{Description: "AC one"},
	})
	return c
}

// ---------------------------------------------------------------------------
// GetField
// ---------------------------------------------------------------------------

func TestGetField_Scalars(t *testing.T) {
	c := baseCard()
	cases := []struct {
		key  string
		want interface{}
	}{
		{"id", "CD-1"},
		{"title", "Title"},
		{"description", "desc"},
		{"status", string(StatusBacklog)},
		{"priority", string(PriorityHigh)},
		{"agent", ""},
		{"branch", ""},
	}
	for _, tc := range cases {
		v, err := GetField(c, tc.key)
		if err != nil {
			t.Errorf("GetField(%q): unexpected error %v", tc.key, err)
			continue
		}
		if v != tc.want {
			t.Errorf("GetField(%q): want %v, got %v", tc.key, tc.want, v)
		}
	}
}

func TestGetField_AcIndexed(t *testing.T) {
	c := baseCard()
	v, err := GetField(c, "ac[0].met")
	if err != nil {
		t.Fatalf("ac[0].met: %v", err)
	}
	if v != false {
		t.Errorf("ac[0].met: want false, got %v", v)
	}
	v, err = GetField(c, "ac[1].description")
	if err != nil {
		t.Fatalf("ac[1].description: %v", err)
	}
	if v != "AC one" {
		t.Errorf("ac[1].description: want 'AC one', got %v", v)
	}
}

func TestGetField_OutOfRange(t *testing.T) {
	c := baseCard()
	_, err := GetField(c, "ac[99].met")
	if !errors.Is(err, ErrIndexOutOfRange) {
		t.Errorf("want ErrIndexOutOfRange, got %v", err)
	}
}

func TestGetField_Unknown(t *testing.T) {
	c := baseCard()
	_, err := GetField(c, "nonexistent_field")
	if !errors.Is(err, ErrFieldNotFound) {
		t.Errorf("want ErrFieldNotFound, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// SetCardField — allowlist enforcement
// ---------------------------------------------------------------------------

func TestSetCardField_Priority(t *testing.T) {
	c := baseCard()
	if err := SetCardField(&c, "priority", "low"); err != nil {
		t.Fatalf("set priority: %v", err)
	}
	if c.Priority != PriorityLow {
		t.Errorf("want PriorityLow, got %v", c.Priority)
	}
}

func TestSetCardField_Title(t *testing.T) {
	c := baseCard()
	if err := SetCardField(&c, "title", "New title"); err != nil {
		t.Fatalf("set title: %v", err)
	}
	if c.Title != "New title" {
		t.Errorf("want 'New title', got %q", c.Title)
	}
}

func TestSetCardField_TitleEmpty(t *testing.T) {
	c := baseCard()
	if err := SetCardField(&c, "title", "   "); !errors.Is(err, ErrEmptyTitle) {
		t.Errorf("empty title: want ErrEmptyTitle, got %v", err)
	}
}

func TestSetCardField_AcMet(t *testing.T) {
	c := baseCard()
	if err := SetCardField(&c, "ac[0].met", "true"); err != nil {
		t.Fatalf("set ac[0].met: %v", err)
	}
	if !c.Criteria[0].Met {
		t.Error("ac[0].met should be true")
	}
	if err := SetCardField(&c, "ac[0].met", "false"); err != nil {
		t.Fatalf("unset ac[0].met: %v", err)
	}
	if c.Criteria[0].Met {
		t.Error("ac[0].met should be false")
	}
}

func TestSetCardField_AcMetInvalidValue(t *testing.T) {
	c := baseCard()
	err := SetCardField(&c, "ac[0].met", "maybe")
	if !errors.Is(err, ErrInvalidFieldPath) {
		t.Errorf("want ErrInvalidFieldPath, got %v", err)
	}
}

func TestSetCardField_NotWritable(t *testing.T) {
	c := baseCard()
	err := SetCardField(&c, "status", "doing")
	if !errors.Is(err, ErrFieldNotWritable) {
		t.Errorf("want ErrFieldNotWritable, got %v", err)
	}
}

func TestSetCardField_GatesEvidenceDelegated(t *testing.T) {
	c := baseCard()
	err := SetCardField(&c, "gates[0].evidence", "proof")
	if !errors.Is(err, ErrFieldNotWritable) {
		t.Errorf("gates[N].evidence must return ErrFieldNotWritable from SetCardField, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// IsWritablePath
// ---------------------------------------------------------------------------

func TestIsWritablePath(t *testing.T) {
	yes := []string{"priority", "description", "title", "ac[0].met", "ac[99].met", "gates[0].evidence", "gates[5].evidence"}
	no := []string{"status", "id", "ac[0].description", "agent", "branch", ""}

	for _, k := range yes {
		if !IsWritablePath(k) {
			t.Errorf("IsWritablePath(%q) should be true", k)
		}
	}
	for _, k := range no {
		if IsWritablePath(k) {
			t.Errorf("IsWritablePath(%q) should be false", k)
		}
	}
}

// ---------------------------------------------------------------------------
// ArrayAdd / ArrayRemove
// ---------------------------------------------------------------------------

func TestArrayAdd_AC(t *testing.T) {
	c := baseCard()
	if err := ArrayAdd(&c, "ac", "New criterion"); err != nil {
		t.Fatalf("ArrayAdd: %v", err)
	}
	if len(c.Criteria) != 3 {
		t.Errorf("want 3 criteria, got %d", len(c.Criteria))
	}
	if c.Criteria[2].Description != "New criterion" {
		t.Errorf("wrong description: %q", c.Criteria[2].Description)
	}
}

func TestArrayAdd_EmptyValue(t *testing.T) {
	c := baseCard()
	err := ArrayAdd(&c, "ac", "  ")
	if !errors.Is(err, ErrInvalidFieldPath) {
		t.Errorf("want ErrInvalidFieldPath, got %v", err)
	}
}

func TestArrayAdd_UnsupportedArray(t *testing.T) {
	c := baseCard()
	err := ArrayAdd(&c, "gates", "something")
	if !errors.Is(err, ErrArrayNotSupported) {
		t.Errorf("want ErrArrayNotSupported, got %v", err)
	}
}

func TestArrayRemove_AC(t *testing.T) {
	c := baseCard()
	if err := ArrayRemove(&c, "ac", 0); err != nil {
		t.Fatalf("ArrayRemove: %v", err)
	}
	if len(c.Criteria) != 1 {
		t.Errorf("want 1 criterion, got %d", len(c.Criteria))
	}
	if c.Criteria[0].Description != "AC one" {
		t.Errorf("wrong remaining criterion: %q", c.Criteria[0].Description)
	}
}

func TestArrayRemove_OutOfRange(t *testing.T) {
	c := baseCard()
	err := ArrayRemove(&c, "ac", 99)
	if !errors.Is(err, ErrIndexOutOfRange) {
		t.Errorf("want ErrIndexOutOfRange, got %v", err)
	}
}

func TestArrayRemove_UnsupportedArray(t *testing.T) {
	c := baseCard()
	err := ArrayRemove(&c, "gates", 0)
	if !errors.Is(err, ErrArrayNotSupported) {
		t.Errorf("want ErrArrayNotSupported, got %v", err)
	}
}
