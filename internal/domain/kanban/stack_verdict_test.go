package kanban_test

import (
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func TestNewStackVerdictInvariants(t *testing.T) {
	base := kanban.StackVerdict{
		WorkspaceID: "ukar",
		CardID:      "CD-HOS-01",
		CommitSHA:   "abc123",
		PatchID:     "pid1",
		AuthorID:    "antigravity",
		JudgeID:     "verifier-1",
		Verdict:     kanban.VerdictPass,
		LiveProof:   "curl /mcp/core -> 200",
	}
	got, err := kanban.NewStackVerdict(base)
	if err != nil {
		t.Fatalf("valid verdict failed: %v", err)
	}
	if got.Verdict != kanban.VerdictPass {
		t.Fatalf("verdict = %q, want PASS", got.Verdict)
	}

	self := base
	self.JudgeID = "ANTIGRAVITY"
	if _, err := kanban.NewStackVerdict(self); !errors.Is(err, kanban.ErrSelfVerificationForbidden) {
		t.Fatalf("self-verification err = %v, want ErrSelfVerificationForbidden", err)
	}

	noProof := base
	noProof.LiveProof = "   "
	if _, err := kanban.NewStackVerdict(noProof); !errors.Is(err, kanban.ErrLiveProofRequired) {
		t.Fatalf("missing live_proof err = %v, want ErrLiveProofRequired", err)
	}

	badVerdict := base
	badVerdict.Verdict = "MAYBE"
	if _, err := kanban.NewStackVerdict(badVerdict); !errors.Is(err, kanban.ErrInvalidVerdict) {
		t.Fatalf("invalid verdict err = %v, want ErrInvalidVerdict", err)
	}

	// Non-PASS verdicts do not require live_proof.
	blocked := base
	blocked.Verdict = kanban.VerdictBlocked
	blocked.LiveProof = ""
	if _, err := kanban.NewStackVerdict(blocked); err != nil {
		t.Fatalf("BLOCKED verdict without live_proof failed: %v", err)
	}
}

func TestEvaluateStackCeiling(t *testing.T) {
	commits := []kanban.StackCommit{
		{SHA: "c1", PatchID: "p1", Subject: "one"},
		{SHA: "c2", PatchID: "p2", Subject: "two"},
		{SHA: "c3", PatchID: "p3", Subject: "three"},
	}

	// Gap in the middle stops ceiling at c1 even though c3 passed.
	eval := kanban.EvaluateStackCeiling("v1.1.0", "HEAD", commits, map[string]kanban.StackVerdict{
		"p1": {PatchID: "p1", Verdict: kanban.VerdictPass, JudgeID: "j1"},
		"p3": {PatchID: "p3", Verdict: kanban.VerdictPass, JudgeID: "j1"},
	})
	if eval.ReadyToLand || eval.VerifiedContiguous != 1 || eval.CeilingSHA != "c1" || eval.FirstBlockerSHA != "c2" {
		t.Fatalf("unexpected gap eval: %+v", eval)
	}

	// Full PASS prefix -> ReadyToLand.
	full := kanban.EvaluateStackCeiling("v1.1.0", "HEAD", commits, map[string]kanban.StackVerdict{
		"p1": {PatchID: "p1", Verdict: kanban.VerdictPass, JudgeID: "j1"},
		"p2": {PatchID: "p2", Verdict: kanban.VerdictPass, JudgeID: "j2"},
		"p3": {PatchID: "p3", Verdict: kanban.VerdictPass, JudgeID: "j3"},
	})
	if !full.ReadyToLand || full.VerifiedContiguous != 3 || full.CeilingSHA != "c3" || full.FirstBlockerSHA != "" {
		t.Fatalf("unexpected full eval: %+v", full)
	}

	// Empty stack is never ReadyToLand.
	empty := kanban.EvaluateStackCeiling("v1.1.0", "v1.1.0", nil, nil)
	if empty.ReadyToLand {
		t.Fatal("empty stack must not be ReadyToLand")
	}
}
