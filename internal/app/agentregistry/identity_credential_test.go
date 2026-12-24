package agentregistry

import (
	"context"
	"testing"
	"time"

	domainagent "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// memSecretStore is an in-memory IdentitySecretStore for testing the service
// without a database.
type memSecretStore struct {
	m map[string]domainagent.IdentitySecret
}

func newMemStore() *memSecretStore {
	return &memSecretStore{m: map[string]domainagent.IdentitySecret{}}
}

func (s *memSecretStore) key(ws, alias string) string { return ws + "\x1f" + alias }

func (s *memSecretStore) Get(_ context.Context, ws, alias string) (domainagent.IdentitySecret, error) {
	rec, ok := s.m[s.key(ws, alias)]
	if !ok {
		return domainagent.IdentitySecret{}, domainagent.ErrIdentitySecretNotFound
	}
	return rec, nil
}

func (s *memSecretStore) Put(_ context.Context, rec domainagent.IdentitySecret) error {
	s.m[s.key(rec.WorkspaceID, rec.Alias)] = rec
	return nil
}

func (s *memSecretStore) Delete(_ context.Context, ws, alias string) error {
	delete(s.m, s.key(ws, alias))
	return nil
}

// CD-1272 AC1/AC2: a minted secret verifies for its identity, a wrong secret does
// not, and an unknown identity yields (false, nil) rather than an error.
func TestIdentityCredential_IssueAndVerify(t *testing.T) {
	ctx := context.Background()
	svc := NewIdentityCredentialService(newMemStore(), nil, 0)

	secret, rec, err := svc.Issue(ctx, "back-end", "go-workers")
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if secret == "" || rec.SecretHash == "" {
		t.Fatalf("Issue must return a non-empty secret and store a hash")
	}
	// Workspace normalization: stored under the upper-cased identity.
	if rec.WorkspaceID != "BACK-END" {
		t.Fatalf("workspace must be normalized, got %q", rec.WorkspaceID)
	}

	ok, err := svc.Verify(ctx, "BACK-END", "go-workers", secret)
	if err != nil || !ok {
		t.Fatalf("correct secret must verify, got ok=%v err=%v", ok, err)
	}
	// Casing-insensitive workspace on verify too.
	if ok, _ := svc.Verify(ctx, "back-end", "go-workers", secret); !ok {
		t.Fatalf("verify must be workspace-casing-insensitive")
	}
	if ok, _ := svc.Verify(ctx, "BACK-END", "go-workers", "wrong-secret"); ok {
		t.Fatalf("a wrong secret must not verify")
	}
	if ok, err := svc.Verify(ctx, "BACK-END", "never-issued", secret); ok || err != nil {
		t.Fatalf("unknown identity must yield (false, nil), got ok=%v err=%v", ok, err)
	}
}

// CD-1272 AC2: an expired credential does not verify (rotation deadline enforced).
func TestIdentityCredential_Expiry(t *testing.T) {
	ctx := context.Background()
	base := time.Unix(1_700_000_000, 0)
	now := base
	store := newMemStore()
	svc := NewIdentityCredentialService(store, func() time.Time { return now }, time.Hour)

	secret, _, err := svc.Issue(ctx, "ws", "agent")
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if ok, _ := svc.Verify(ctx, "ws", "agent", secret); !ok {
		t.Fatalf("fresh secret must verify")
	}
	now = base.Add(2 * time.Hour) // past the 1h rotation window
	if ok, _ := svc.Verify(ctx, "ws", "agent", secret); ok {
		t.Fatalf("expired secret must not verify")
	}
}

// CD-1272 AC2: re-issuing rotates the secret — the old one stops verifying and the
// new one works (the reactivation-lost-cache path).
func TestIdentityCredential_RotationInvalidatesOld(t *testing.T) {
	ctx := context.Background()
	svc := NewIdentityCredentialService(newMemStore(), nil, 0)

	old, _, err := svc.Issue(ctx, "ws", "agent")
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	fresh, _, err := svc.Issue(ctx, "ws", "agent")
	if err != nil {
		t.Fatalf("re-Issue: %v", err)
	}
	if old == fresh {
		t.Fatalf("rotation must produce a different secret")
	}
	if ok, _ := svc.Verify(ctx, "ws", "agent", old); ok {
		t.Fatalf("old secret must stop verifying after rotation")
	}
	if ok, _ := svc.Verify(ctx, "ws", "agent", fresh); !ok {
		t.Fatalf("new secret must verify after rotation")
	}
}
