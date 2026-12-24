package guard

import (
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

func TestNewSensitiveMatcher(t *testing.T) {
	var m ds.SensitiveMatcher = NewSensitiveMatcher()
	if m == nil {
		t.Fatal("NewSensitiveMatcher returned nil")
	}
}

func TestSensitiveMatcher_Match_SensitivePaths(t *testing.T) {
	m := NewSensitiveMatcher()
	paths := []string{
		".env", "config/prod.env", "keys/server.pem", "~/.ssh/id_rsa", ".aws/credentials",
		"ref:file:app/.env", "ref:file:app/prod.env#L1-3", "ref:file:id_rsa", "REF:FILE:app/prod.env#L1",
		"  app/.env  ", "app/prod.env#L1-3", "secrets#.env", "ref:file:secrets#.env",
	}
	for _, p := range paths {
		rule, sensitive := m.Match(p)
		if !sensitive || rule == "" {
			t.Errorf("Match(%q) = (%q, %v), want a rule name and true", p, rule, sensitive)
		}
	}
}

func TestSensitiveMatcher_Match_RuleName(t *testing.T) {
	m := NewSensitiveMatcher()
	rule, sensitive := m.Match("ref:file:app/prod.env#L1-3")
	if !sensitive || rule != "extension .env" {
		t.Fatalf("Match = (%q, %v), want (%q, true)", rule, sensitive, "extension .env")
	}
}

func TestSensitiveMatcher_Match_NormalPaths(t *testing.T) {
	m := NewSensitiveMatcher()
	paths := []string{"docs/a.md", "ref:file:docs/a.md#L1-3", "ref:file:docs/a.md", "internal/app/main.go#L10", "README.md"}
	for _, p := range paths {
		if rule, sensitive := m.Match(p); sensitive {
			t.Errorf("Match(%q) = (%q, true), want not sensitive", p, rule)
		}
	}
}

func TestSensitiveMatcher_Match_EmptyPath(t *testing.T) {
	m := NewSensitiveMatcher()
	for _, p := range []string{"", "   ", "ref:file:", "#L1"} {
		if rule, sensitive := m.Match(p); sensitive {
			t.Errorf("Match(%q) = (%q, true), want not sensitive", p, rule)
		}
	}
}

func TestSensitiveMatcher_Match_RuleNeverHoldsThePath(t *testing.T) {
	m := NewSensitiveMatcher()
	rule, sensitive := m.Match("ref:file:customer-x/prod.env#L1-3")
	if !sensitive {
		t.Fatal("want sensitive")
	}
	if strings.Contains(rule, "customer-x") {
		t.Fatalf("rule %q holds a part of the path", rule)
	}
}
