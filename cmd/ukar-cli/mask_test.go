package main

import (
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

func TestMaskSecrets(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"jwt", "token eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N"},
		{"email", "contact alice.dev@example.com now"},
		{"cpf", "doc 123.456.789-00 here"},
		{"apikey", "api_key=AKIA1234567890ABCDEF secret"}, // hygiene:synthetic-test-fixture
		{"google", "key AIzaSyA1234567890abcdefghijklmnopqrstuvw"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out := maskSecrets(c.in)
			if !strings.Contains(out, "[MASKED]") {
				t.Errorf("expected [MASKED] in %q", out)
			}
		})
	}
	// Plain text must be untouched.
	if got := maskSecrets("just a normal log line"); got != "just a normal log line" {
		t.Errorf("plain text altered: %q", got)
	}
}

func TestMaskRunRecord(t *testing.T) {
	rec := runbook.RunRecord{Steps: []runbook.StepResult{
		{Index: 0, Detail: "failed: password=hunter2supersecret leaked"},
		{Index: 1, Detail: "ok"},
	}}
	masked := maskRunRecord(rec)
	if strings.Contains(masked.Steps[0].Detail, "hunter2supersecret") {
		t.Errorf("secret leaked in audit: %q", masked.Steps[0].Detail)
	}
	if masked.Steps[1].Detail != "ok" {
		t.Errorf("clean detail altered: %q", masked.Steps[1].Detail)
	}
}
