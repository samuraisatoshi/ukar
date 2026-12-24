package runbookforge

import (
	"errors"
	"testing"
)

func validCandidate(t *testing.T) RunbookCandidate {
	t.Helper()
	c, err := NewRunbookCandidate("WS", "probe LAN host", "python3 asyncio probe <ADDR>", "python3 asyncio probe <ADDR>", 2,
		[]string{"occ-1", "occ-2"})
	if err != nil {
		t.Fatalf("NewRunbookCandidate: %v", err)
	}
	return c
}

func TestNew_Validations(t *testing.T) {
	cases := []struct {
		name            string
		ws, title, skel string
		occs            []string
		want            error
	}{
		{"ok", "WS", "t", "skel", []string{"o"}, nil},
		{"empty ws", "", "t", "skel", []string{"o"}, ErrEmptyWorkspace},
		{"empty title", "WS", "  ", "skel", []string{"o"}, ErrEmptyTitle},
		{"empty skeleton", "WS", "t", "", []string{"o"}, ErrEmptySkeleton},
		{"blank skeleton", "WS", "t", "   ", []string{"o"}, ErrEmptySkeleton},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewRunbookCandidate(tc.ws, tc.title, tc.skel, "sample", 2, tc.occs)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestNew_DefaultsAndHash(t *testing.T) {
	c := validCandidate(t)
	if c.Status != CandidateDraft {
		t.Errorf("status = %q, want draft", c.Status)
	}
	if c.ID == "" {
		t.Error("ID must be set")
	}
	if c.OpSignatureHash != OpSignatureHash("python3 asyncio probe <ADDR>") {
		t.Error("OpSignatureHash must match the exported hash of the skeleton")
	}
	// Hash is normalization-stable (trim + case-fold).
	if OpSignatureHash("  Python3 Asyncio Probe <ADDR> ") != OpSignatureHash("python3 asyncio probe <addr>") {
		t.Error("OpSignatureHash must be trim/case-insensitive")
	}
	// Blank occurrence IDs are dropped.
	c2, _ := NewRunbookCandidate("WS", "t", "skel", "  sample  ", 2, []string{"keep", "", "  "})
	if len(c2.SourceOccurrenceIDs) != 1 || c2.SourceOccurrenceIDs[0] != "keep" {
		t.Errorf("blank occurrence IDs must be dropped, got %v", c2.SourceOccurrenceIDs)
	}
	// SampleMasked is trimmed.
	if c2.SampleMasked != "sample" {
		t.Errorf("SampleMasked = %q, want trimmed \"sample\"", c2.SampleMasked)
	}
}

func TestNew_ReuseCountClamp(t *testing.T) {
	c, _ := NewRunbookCandidate("WS", "t", "skel", "s", 0, []string{"o"})
	if c.ReuseCount != 1 {
		t.Errorf("reuseCount<1 must clamp to 1, got %d", c.ReuseCount)
	}
}

func TestPromote(t *testing.T) {
	c := validCandidate(t)
	if err := c.Promote("RB-123"); err != nil {
		t.Fatalf("Promote: %v", err)
	}
	if c.Status != CandidatePromoted || c.PromotedRunbookID != "RB-123" {
		t.Errorf("after Promote: status=%q runbook=%q", c.Status, c.PromotedRunbookID)
	}
	// Second promote is an invalid transition.
	if err := c.Promote("RB-999"); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("re-promote err = %v, want ErrInvalidTransition", err)
	}
}

func TestReject(t *testing.T) {
	c := validCandidate(t)
	if err := c.Reject(); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if c.Status != CandidateRejected {
		t.Errorf("status = %q, want rejected", c.Status)
	}
	if err := c.Promote("RB-1"); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("promote-after-reject err = %v, want ErrInvalidTransition", err)
	}
}

func TestReadyForPromotion(t *testing.T) {
	c := validCandidate(t) // reuse 2, draft
	if !c.ReadyForPromotion() {
		t.Error("reuse>=2 + draft must be ready")
	}
	c1, _ := NewRunbookCandidate("WS", "t", "skel", "s", 1, []string{"o"})
	if c1.ReadyForPromotion() {
		t.Error("reuse 1 must NOT be ready")
	}
	promoted := validCandidate(t)
	_ = promoted.Promote("RB-1")
	if promoted.ReadyForPromotion() {
		t.Error("promoted must NOT be ready")
	}
}
