package context_test

import (
	"strings"
	"testing"
	"time"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
)

func TestSanitizeTSVCell(t *testing.T) {
	cases := map[string]string{
		"plain text":          "plain text",
		"a\tb\nc\rd":          "a b c d",
		"=SUM(A1:A2)":         "'=SUM(A1:A2)",
		"+cmd":                "'+cmd",
		"-100":                "'-100",
		"@formula":            "'@formula",
		"  \t=1+1\n ":         "'=1+1",
	}
	for in, want := range cases {
		if got := ctxdomain.SanitizeTSVCell(in); got != want {
			t.Fatalf("SanitizeTSVCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildDecisionTrailOrderAndIsolation(t *testing.T) {
	t0 := time.Date(2026, 12, 23, 18, 0, 0, 0, time.UTC)
	t1 := t0.Add(1 * time.Minute)
	t2 := t0.Add(2 * time.Minute)
	t3 := t0.Add(3 * time.Minute)

	sess := ctxdomain.Session{
		ID:          "s-1",
		WorkspaceID: "ukar",
		Purpose:     "Ship v1.3.0",
		SessionType: ctxdomain.SessionTypeCardWork,
		State:       ctxdomain.SessionStateCompleted,
		Summary:     "Done",
		StartedAt:   t0,
		FinishedAt:  &t3,
	}
	notes := []ctxdomain.Note{
		{ID: "n-1", SessionID: "s-1", Type: ctxdomain.NoteTypeDecision, Content: "=evil\tline", Tags: []string{"arch", "tsv"}, CreatedAt: t1},
		{ID: "n-other", SessionID: "s-2", Type: ctxdomain.NoteTypeNote, Content: "leak", CreatedAt: t1},
	}
	cps := []ctxdomain.Checkpoint{
		{ID: "cp-1", SessionID: "s-1", Sequence: 1, Content: "midway", CurrentAction: "verify", PlanState: "doing", CreatedAt: t2},
	}

	trail := ctxdomain.BuildDecisionTrail(sess, notes, cps)
	if trail.RowCount != 4 {
		t.Fatalf("RowCount = %d, want 4; tsv=%q", trail.RowCount, trail.TSV)
	}
	lines := strings.Split(strings.TrimSuffix(trail.TSV, "\n"), "\n")
	if len(lines) != 5 {
		t.Fatalf("lines = %d, want 5", len(lines))
	}
	if lines[0] != ctxdomain.DecisionTrailHeader {
		t.Fatalf("header = %q", lines[0])
	}
	if !strings.Contains(lines[2], "'=evil line") || strings.Contains(trail.TSV, "leak") {
		t.Fatalf("unexpected note row or leak: %s", trail.TSV)
	}
	if !strings.Contains(lines[3], "\tcheckpoint\tmidway\tverify\tcp-1\tdoing") {
		t.Fatalf("unexpected checkpoint row: %q", lines[3])
	}
	if !strings.Contains(lines[4], "\tfinish\tDone\tsession-complete\ts-1\tcompleted") {
		t.Fatalf("unexpected finish row: %q", lines[4])
	}
}
