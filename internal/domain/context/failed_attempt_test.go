package context

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestComputeErrorFingerprint(t *testing.T) {
	fp1 := ComputeErrorFingerprint("Run Go Test", "Exit code 1: missing   import")
	fp2 := ComputeErrorFingerprint("  run\tgo\n test ", "exit CODE 1:\nmissing import")
	if fp1 != fp2 {
		t.Fatalf("expected normalized fingerprints to match: %q != %q", fp1, fp2)
	}
	if len(fp1) != 16 {
		t.Fatalf("expected 16 hex chars, got %d (%q)", len(fp1), fp1)
	}
	fp3 := ComputeErrorFingerprint("Run Go Test", "Exit code 2: timeout")
	if fp1 == fp3 {
		t.Fatalf("expected distinct errors to produce distinct fingerprints: %q", fp1)
	}
}

func TestNewFailedAttemptValidation(t *testing.T) {
	cases := []struct {
		name, ws, approach, errSum string
	}{
		{"empty workspace", "  ", "try A", "boom"},
		{"empty approach", "ws1", "", "boom"},
		{"empty error", "ws1", "try A", "\t"},
	}
	for _, tc := range cases {
		if _, err := NewFailedAttempt(tc.ws, "", "", "", tc.approach, tc.errSum, ""); err == nil {
			t.Fatalf("%s: expected error", tc.name)
		}
	}

	got, err := NewFailedAttempt(" ukar ", " ses-1 ", " CD-1 ", " CT-1 ", " Edit parser ", " Syntax error ", " PRM-1 ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID == "" || got.CreatedAt.IsZero() {
		t.Fatalf("expected ID and CreatedAt to be populated: %+v", got)
	}
	if got.WorkspaceID != "ukar" || got.CardID != "CD-1" || got.TaskID != "CT-1" {
		t.Fatalf("expected trimmed fields: %+v", got)
	}
	wantFP := ComputeErrorFingerprint("Edit parser", "Syntax error")
	if got.ErrorFingerprint != wantFP {
		t.Fatalf("fingerprint = %q, want %q", got.ErrorFingerprint, wantFP)
	}
}

func TestBuildCompactResumeEmpty(t *testing.T) {
	pkt := BuildCompactResume("ukar", "CD-ANTILOOP-01", "", nil, nil, nil, nil, 0)
	if pkt.MaxTokens != MaxCompactResumeTokens {
		t.Fatalf("max_tokens = %d, want %d", pkt.MaxTokens, MaxCompactResumeTokens)
	}
	if pkt.Truncated {
		t.Fatalf("unexpected truncation on empty resume")
	}
	if pkt.TokenEstimate > MaxCompactResumeTokens {
		t.Fatalf("token_estimate = %d > %d", pkt.TokenEstimate, MaxCompactResumeTokens)
	}
	if !strings.Contains(pkt.Summary, "WS=ukar") || !strings.Contains(pkt.Summary, "CARD=CD-ANTILOOP-01") {
		t.Fatalf("summary missing header fields: %q", pkt.Summary)
	}
}

func TestBuildCompactResumeNormal(t *testing.T) {
	now := time.Now().UTC()
	sess := ReconstituteSession("ses-42", "ukar", "Ship anti-loop ledger", SessionStateWip, "agent-1", SessionTypeCardWork, "", now, nil, "", "")
	cps := []Checkpoint{
		{SessionID: "ses-42", Sequence: 1, Content: "old step", CurrentAction: "Old action", PlanState: "phase 1"},
		{SessionID: "ses-42", Sequence: 3, Content: "latest step", CurrentAction: "Write tests", PlanState: "phase 2"},
		{SessionID: "ses-42", Sequence: 2, Content: "mid step", CurrentAction: "Mid action", PlanState: "phase 1.5"},
	}
	notes := []Note{
		{Type: NoteTypeNote, Content: "ignore general note", CreatedAt: now},
		{Type: NoteTypeDecision, Content: "Use normalized SHA-256 prefix", CreatedAt: now.Add(time.Minute)},
		{Type: NoteTypeBlocker, Content: "Wait for migration 0167", CreatedAt: now.Add(2 * time.Minute)},
	}
	fp := ComputeErrorFingerprint("Retry old flag", "unknown flag")
	attempts := []FailedAttempt{
		{Approach: "Retry old flag", ErrorSummary: "unknown flag", ErrorFingerprint: fp},
		{Approach: "Retry old flag", ErrorSummary: "unknown flag", ErrorFingerprint: fp},
		{Approach: "Skip check", ErrorSummary: "422 rejected", ErrorFingerprint: ComputeErrorFingerprint("Skip check", "422 rejected")},
	}

	pkt := BuildCompactResume("ukar", "CD-ANTILOOP-01", "CT-1", &sess, cps, notes, attempts, 999)
	if pkt.MaxTokens != MaxCompactResumeTokens {
		t.Fatalf("expected max_tokens clamped to %d, got %d", MaxCompactResumeTokens, pkt.MaxTokens)
	}
	if pkt.LastAction != "Write tests" || pkt.PlanState != "phase 2" {
		t.Fatalf("expected sequence 3 checkpoint, got action=%q plan=%q", pkt.LastAction, pkt.PlanState)
	}
	if len(pkt.Decisions) != 2 {
		t.Fatalf("expected 2 decisions, got %d (%v)", len(pkt.Decisions), pkt.Decisions)
	}
	if len(pkt.DeadEnds) != 2 || pkt.DeadEnds[0].Count != 2 || pkt.DeadEnds[1].Count != 1 {
		t.Fatalf("unexpected dead ends: %+v", pkt.DeadEnds)
	}
	if !strings.Contains(pkt.Summary, "DO_NOT_REPEAT:") || !strings.Contains(pkt.Summary, "[x2 "+fp+"]") {
		t.Fatalf("summary missing dead-end section: %q", pkt.Summary)
	}
	if strings.Contains(pkt.Summary, "ignore general note") {
		t.Fatalf("general note should not be included in compact resume")
	}
}

func TestBuildCompactResumeEnforcesTokenCap(t *testing.T) {
	now := time.Now().UTC()
	sess := ReconstituteSession("ses-big", "ukar", strings.Repeat("goal-", 60), SessionStateWip, "agent-1", SessionTypeCardWork, "", now, nil, "", "")
	cps := []Checkpoint{{SessionID: "ses-big", Sequence: 1, CurrentAction: strings.Repeat("act-", 60), PlanState: strings.Repeat("plan-", 60)}}

	notes := make([]Note, 0, 100)
	for i := 0; i < 100; i++ {
		notes = append(notes, Note{
			Type:      NoteTypeDecision,
			Content:   fmt.Sprintf("decision-%d-%s", i, strings.Repeat("é", 120)),
			CreatedAt: now.Add(time.Duration(i) * time.Second),
		})
	}
	attempts := make([]FailedAttempt, 0, 50)
	for i := 0; i < 50; i++ {
		ap := fmt.Sprintf("approach-%d-%s", i, strings.Repeat("ã", 80))
		er := fmt.Sprintf("error-%d-%s", i, strings.Repeat("x", 80))
		attempts = append(attempts, FailedAttempt{
			Approach:         ap,
			ErrorSummary:     er,
			ErrorFingerprint: ComputeErrorFingerprint(ap, er),
		})
	}

	pkt := BuildCompactResume("ukar", "CD-ANTILOOP-01", "CT-1", &sess, cps, notes, attempts, MaxCompactResumeTokens)
	if !pkt.Truncated {
		t.Fatalf("expected oversized resume to be truncated")
	}
	if len(pkt.Summary) > MaxCompactResumeChars {
		t.Fatalf("summary len = %d > %d", len(pkt.Summary), MaxCompactResumeChars)
	}
	if pkt.TokenEstimate > MaxCompactResumeTokens {
		t.Fatalf("token_estimate = %d > %d", pkt.TokenEstimate, MaxCompactResumeTokens)
	}
	if !utf8.ValidString(pkt.Summary) {
		t.Fatalf("truncated summary is not valid UTF-8")
	}
	if !strings.Contains(pkt.Summary, "DO_NOT_REPEAT:") {
		t.Fatalf("expected DO_NOT_REPEAT section to be retained: %q", pkt.Summary)
	}
}

func TestTruncateUTF8BytesSmallBounds(t *testing.T) {
	for _, maxBytes := range []int{1, 2, 3} {
		got := truncateUTF8Bytes("ééé", maxBytes)
		if !utf8.ValidString(got) {
			t.Fatalf("maxBytes=%d produced invalid UTF-8: %q", maxBytes, got)
		}
		if len(got) > maxBytes {
			t.Fatalf("maxBytes=%d len=%d exceeds bound", maxBytes, len(got))
		}
	}
}

func TestApplyCompactResumeBudgetTrimsDomainKnowledge(t *testing.T) {
	pkt := CompactResumePacket{
		WorkspaceID: "ukar",
		CardID:      "CD-ONTO-KNOW-03",
		MaxTokens:   100,
		DomainKnowledge: []string{
			"[invariant] INV-1: " + strings.Repeat("a", 120),
			"[constraint] CONST-2: " + strings.Repeat("b", 120),
			"[decision] DEC-3: " + strings.Repeat("c", 120),
		},
		DeadEnds: []DeadEndEntry{{Fingerprint: "abcd1234", Approach: "old", ErrorSummary: "err", Count: 2}},
	}
	out := ApplyCompactResumeBudget(pkt)
	if !out.Truncated {
		t.Fatalf("expected oversized domain knowledge to trigger truncation")
	}
	if out.TokenEstimate > 100 {
		t.Fatalf("token_estimate = %d > 100", out.TokenEstimate)
	}
	if !strings.Contains(out.Summary, "DO_NOT_REPEAT:") {
		t.Fatalf("expected DO_NOT_REPEAT retained after trimming domain knowledge: %q", out.Summary)
	}
}
