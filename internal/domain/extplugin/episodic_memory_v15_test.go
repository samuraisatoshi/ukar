package extplugin

import (
	"errors"
	"strings"
	"testing"
)

func TestCanonicalTopic(t *testing.T) {
	cases := []struct {
		name  string
		parts []string
		want  string
	}{
		{"skips card id", []string{"CD-42", "Fix Gemini batchEmbedContents"}, "gemini-batchembedcontents"},
		{"skips kb id and uuid", []string{"KB-9", "550e8400-e29b-41d4-a716-446655440000", "pg-migrations"}, "pg-migrations"},
		{"skips timestamp", []string{"2026-12-31T12:00:00Z", "swarm-runtime"}, "swarm-runtime"},
		{"prefers explicit domain", []string{"auth-oauth-pkce", "CD-101", "Refactor login"}, "auth-oauth-pkce"},
		{"fallback general when only ephemeral", []string{"CD-10", "CT-1", "KB-99", "2026-12-31"}, "general"},
		{"caps at 63 chars", []string{strings.Repeat("alpha-", 20)}, ""},
	}
	for _, tc := range cases {
		got := CanonicalTopic(tc.parts...)
		if tc.want != "" && got != tc.want {
			t.Errorf("%s: CanonicalTopic(%v) = %q, want %q", tc.name, tc.parts, got, tc.want)
		}
		if len(got) > 63 || got == "" {
			t.Errorf("%s: invalid length %d for %q", tc.name, len(got), got)
		}
	}
}

func TestValidateV15Requests(t *testing.T) {
	if err := ValidatePrecheckRequest(PrecheckRequest{Workspace: "ukar", Topic: "wal-replay", Action: "skip corrupt tail"}); err != nil {
		t.Fatalf("valid precheck rejected: %v", err)
	}
	if err := ValidatePrecheckRequest(PrecheckRequest{Workspace: "../bad"}); !errors.Is(err, ErrInvalidContractRequest) {
		t.Fatalf("expected invalid slug error, got %v", err)
	}
	if err := ValidateQuarantineReviewRequest(QuarantineReviewRequest{Workspace: "ukar", Op: "list"}); err != nil {
		t.Fatalf("valid list rejected: %v", err)
	}
	if err := ValidateQuarantineReviewRequest(QuarantineReviewRequest{Workspace: "ukar", Op: "promote"}); !errors.Is(err, ErrInvalidContractRequest) {
		t.Fatalf("promote without claim_id must fail, got %v", err)
	}
	if err := ValidateQuarantineReviewRequest(QuarantineReviewRequest{Workspace: "ukar", Op: "reject", ClaimID: 12}); err != nil {
		t.Fatalf("valid reject rejected: %v", err)
	}
}
