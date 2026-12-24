package dmapp

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

func ctEntity(fqn string) domainmap.CodeEntity { return domainmap.CodeEntity{FQN: fqn} }

func ctRel(from, to string, kind domainmap.RelationKind) domainmap.Relation {
	return domainmap.Relation{From: from, To: to, Kind: kind}
}

func TestSummarizeCallTargets_CountsOnlyCallsAndMatchesAgainstEntities(t *testing.T) {
	entities := []domainmap.CodeEntity{ctEntity("a.A"), ctEntity("a.B"), ctEntity("a.C")}
	relations := []domainmap.Relation{
		ctRel("a.A", "a.B", domainmap.RelationKindCalls),
		ctRel("a.A", "x.Missing", domainmap.RelationKindCalls),
		ctRel("a.B", "a.C", domainmap.RelationKindCalls),
		ctRel("a.A", "a.B", domainmap.RelationKindImports), // not a call: not counted
	}
	s := SummarizeCallTargets(entities, relations)
	if s.Calls != 3 || s.Matched != 2 {
		t.Fatalf("calls=%d matched=%d, want 3 and 2", s.Calls, s.Matched)
	}
	if rate, ok := s.Rate(); !ok || rate < 0.66 || rate > 0.67 {
		t.Errorf("rate = %v ok=%v, want about 0.667", rate, ok)
	}
}

func TestLogCallTargets_NoCallRelationsLogsNoRate(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(slog.NewTextHandler(&buf, nil))
	opts := domainmap.ExtractOptions{WorkspaceID: "ws", Root: "/r", Language: "rust"}

	LogCallTargets(l, opts, SummarizeCallTargets([]domainmap.CodeEntity{ctEntity("a.A")}, nil))
	out := buf.String()
	if !strings.Contains(out, "calls=0") || !strings.Contains(out, "language=rust") {
		t.Errorf("log %q must carry calls=0 and the language", out)
	}
	if strings.Contains(out, "rate=") {
		t.Errorf("log %q must not carry a rate when there are no call relations", out)
	}
}

func TestLogCallTargets_WithCallsLogsRootLanguageModeAndRate(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(slog.NewTextHandler(&buf, nil))
	opts := domainmap.ExtractOptions{WorkspaceID: "ws", Root: "/r", Language: "kotlin", Mode: domainmap.ExtractModeSyntax}
	s := SummarizeCallTargets([]domainmap.CodeEntity{ctEntity("a.A"), ctEntity("a.B")},
		[]domainmap.Relation{ctRel("a.A", "a.B", domainmap.RelationKindCalls), ctRel("a.A", "z", domainmap.RelationKindCalls)})
	LogCallTargets(l, opts, s)
	out := buf.String()
	for _, want := range []string{"domainmap call-target match", "root=/r", "language=kotlin", "mode=syntax", "calls=2", "matched=1", "rate=0.5"} {
		if !strings.Contains(out, want) {
			t.Errorf("log %q must contain %q", out, want)
		}
	}
}
