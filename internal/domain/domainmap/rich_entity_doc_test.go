package domainmap

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBuildRichEntityDoc_DeterministicAndIncludesAllFields(t *testing.T) {
	ent := CodeEntity{
		FQN:         "pkg/billing.Charge",
		Kind:        EntityKindFunc,
		Name:        "Charge",
		Package:     "pkg/billing",
		File:        "pkg/billing/charge.go",
		Line:        42,
		WorkspaceID: "ws-1",
	}
	rctxA := RichEntityContext{
		Signature:       "func Charge(ctx context.Context, amount int) error",
		Docstring:       "Applies an idempotent billing charge.",
		SecurityRoles:   []string{"db_access", "http_handler", "db_access"},
		Capabilities:    []string{"CAP-PAY", "CAP-BILL"},
		RuleIDs:         []string{"BR-02", "BR-01"},
		RuleTitles:      []string{"Idempotent charge"},
		InvariantIDs:    []string{"INV-NONNEG"},
		ObjectiveTitles: []string{"Zero double billing"},
		ProblemIDs:      []string{"PRB-DUP"},
		ProblemTitles:   []string{"Duplicate payment retry"},
		Calls:           []string{"pkg/ledger.Debit", "pkg/audit.Log"},
		CalledBy:        []string{"pkg/api.PayHandler"},
	}
	rctxB := RichEntityContext{
		Signature:       rctxA.Signature,
		Docstring:       rctxA.Docstring,
		SecurityRoles:   []string{"http_handler", "db_access"},
		Capabilities:    []string{"CAP-BILL", "CAP-PAY", "CAP-BILL"},
		RuleIDs:         []string{"BR-01", "BR-02"},
		RuleTitles:      []string{"Idempotent charge"},
		InvariantIDs:    []string{"INV-NONNEG"},
		ObjectiveTitles: []string{"Zero double billing"},
		ProblemIDs:      []string{"PRB-DUP"},
		ProblemTitles:   []string{"Duplicate payment retry"},
		Calls:           []string{"pkg/audit.Log", "pkg/ledger.Debit"},
		CalledBy:        []string{"pkg/api.PayHandler"},
	}

	docA := BuildRichEntityDoc(ent, rctxA)
	docB := BuildRichEntityDoc(ent, rctxB)

	if docA.Content != docB.Content || docA.ContentHash != docB.ContentHash || docA.Revision != docB.Revision {
		t.Fatalf("expected deterministic output:\nA=%q (%s)\nB=%q (%s)", docA.Content, docA.ContentHash, docB.Content, docB.ContentHash)
	}
	if len(docA.ContentHash) != 64 {
		t.Fatalf("want 64-char SHA-256 hex, got %d (%q)", len(docA.ContentHash), docA.ContentHash)
	}
	if docA.Revision != docA.ContentHash[:revisionHexChars] {
		t.Fatalf("revision mismatch: %q vs %q", docA.Revision, docA.ContentHash[:revisionHexChars])
	}
	for _, needle := range []string{
		"signature: func Charge",
		"doc: Applies an idempotent billing charge.",
		"security_roles: db_access, http_handler",
		"capabilities: CAP-BILL, CAP-PAY",
		"rules: BR-01, BR-02, Idempotent charge",
		"invariants: INV-NONNEG",
		"objectives: Zero double billing",
		"problems: Duplicate payment retry, PRB-DUP",
		"calls: pkg/audit.Log, pkg/ledger.Debit",
		"called_by: pkg/api.PayHandler",
	} {
		if !strings.Contains(docA.Content, needle) {
			t.Errorf("content missing %q:\n%s", needle, docA.Content)
		}
	}
	wantTags := map[string]string{
		"capability":     "CAP-BILL,CAP-PAY",
		"rule_ids":       "BR-01,BR-02",
		"invariant_ids":  "INV-NONNEG",
		"problem_ids":    "PRB-DUP",
		"security_roles": "db_access,http_handler",
	}
	for k, want := range wantTags {
		if got := docA.Tags[k]; got != want {
			t.Errorf("tag %q = %q, want %q", k, got, want)
		}
	}
}

func TestBuildRichEntityDoc_RuneCapAndHashSensitivity(t *testing.T) {
	ent := CodeEntity{FQN: "pkg.Big", Kind: EntityKindFunc, Name: "Big", File: "big.go", Line: 1}
	many := make([]string, 300)
	for i := range many {
		many[i] = fmt.Sprintf("pkg/sub.FunctionNumber%03d", i)
	}
	doc1 := BuildRichEntityDoc(ent, RichEntityContext{
		Docstring: strings.Repeat("é", 600),
		Calls:     many,
		CalledBy:  many,
	})
	if r := utf8.RuneCountInString(doc1.Content); r > RichEntityDocMaxRunes {
		t.Fatalf("content runes = %d, exceeds cap %d", r, RichEntityDocMaxRunes)
	}
	if !utf8.ValidString(doc1.Content) {
		t.Fatal("content must remain valid UTF-8")
	}

	doc2 := BuildRichEntityDoc(ent, RichEntityContext{
		Docstring: strings.Repeat("é", 600),
		RuleIDs:   []string{"BR-NEW"},
		Calls:     many,
		CalledBy:  many,
	})
	if doc1.ContentHash == doc2.ContentHash {
		t.Fatal("adding a linked rule must change ContentHash")
	}
	if len(doc1.Tags) != 0 {
		t.Fatalf("expected empty tags omitted, got %+v", doc1.Tags)
	}
}
