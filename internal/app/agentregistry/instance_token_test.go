package agentregistry_test

import (
	"errors"
	"testing"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
)

func TestDeriveInstanceToken_Deterministic(t *testing.T) {
	secret := []byte("shared-secret")
	a, err := appregistry.DeriveInstanceToken(secret, "instance-a")
	if err != nil {
		t.Fatalf("DeriveInstanceToken: %v", err)
	}
	b, err := appregistry.DeriveInstanceToken(secret, "instance-a")
	if err != nil {
		t.Fatalf("DeriveInstanceToken: %v", err)
	}
	if a != b {
		t.Fatalf("DeriveInstanceToken not deterministic: %q != %q", a, b)
	}
}

// TestDeriveInstanceToken_DistinctPerInstance covers the property the whole
// design depends on: a token minted for one instance must not double as a
// valid token for a different instance under the same secret.
func TestDeriveInstanceToken_DistinctPerInstance(t *testing.T) {
	secret := []byte("shared-secret")
	a, err := appregistry.DeriveInstanceToken(secret, "instance-a")
	if err != nil {
		t.Fatalf("DeriveInstanceToken: %v", err)
	}
	b, err := appregistry.DeriveInstanceToken(secret, "instance-b")
	if err != nil {
		t.Fatalf("DeriveInstanceToken: %v", err)
	}
	if a == b {
		t.Fatal("DeriveInstanceToken produced the same token for two different instance IDs")
	}
}

func TestDeriveInstanceToken_DistinctPerSecret(t *testing.T) {
	a, err := appregistry.DeriveInstanceToken([]byte("secret-1"), "instance-a")
	if err != nil {
		t.Fatalf("DeriveInstanceToken: %v", err)
	}
	b, err := appregistry.DeriveInstanceToken([]byte("secret-2"), "instance-a")
	if err != nil {
		t.Fatalf("DeriveInstanceToken: %v", err)
	}
	if a == b {
		t.Fatal("DeriveInstanceToken produced the same token for two different secrets")
	}
}

// TestDeriveInstanceToken_EmptySecretRejected covers the review finding: the
// function must structurally refuse an empty secret (ErrEmptySecret) rather
// than relying solely on every caller already gating on tokenConfigured —
// the same degenerate case agent.health's SEC-019 guard already protects
// against on the direct-secret path.
func TestDeriveInstanceToken_EmptySecretRejected(t *testing.T) {
	_, err := appregistry.DeriveInstanceToken(nil, "instance-a")
	if !errors.Is(err, appregistry.ErrEmptySecret) {
		t.Fatalf("error = %v, want ErrEmptySecret", err)
	}
	_, err = appregistry.DeriveInstanceToken([]byte{}, "instance-a")
	if !errors.Is(err, appregistry.ErrEmptySecret) {
		t.Fatalf("error = %v, want ErrEmptySecret", err)
	}
}
