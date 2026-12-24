package shared

import (
	"errors"
	"testing"
	"time"
)

func TestOwnership_Validate(t *testing.T) {
	cases := []struct {
		name    string
		own     Ownership
		gov     string
		wantErr error
	}{
		{"owner set, not platform → ok", Ownership{OwnerWorkspaceID: "COMP"}, "ORCH", nil},
		{"empty owner → ErrOwnerRequired", Ownership{}, "ORCH", ErrOwnerRequired},
		{"platform owned by orchestrator → ok", Ownership{OwnerWorkspaceID: "ORCH", PlatformOwned: true}, "ORCH", nil},
		{"platform owned by component → mismatch", Ownership{OwnerWorkspaceID: "COMP", PlatformOwned: true}, "ORCH", ErrPlatformOwnerMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.own.Validate(tc.gov)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Validate = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestOwnership_ReadWrite(t *testing.T) {
	o := Ownership{OwnerWorkspaceID: "COMP-A", Consumers: []string{"COMP-B", "COMP-C"}}
	// write: only owner
	if !o.CanWrite("COMP-A") {
		t.Fatal("owner must be able to write")
	}
	if o.CanWrite("COMP-B") {
		t.Fatal("non-owner consumer must NOT write")
	}
	if o.CanWrite("ORCH") {
		t.Fatal("orchestrator must NOT write by storage alone")
	}
	// read: owner, consumers, orchestrator
	for _, ws := range []string{"COMP-A", "COMP-B", "COMP-C", "ORCH"} {
		if !o.CanRead(ws, "ORCH") {
			t.Fatalf("%s should be able to read", ws)
		}
	}
	if o.CanRead("STRANGER", "ORCH") {
		t.Fatal("unrelated workspace must NOT read")
	}
}

// TestOwnership_DelegatedWrite is the regression test for Decision D
// (2026-08-29): a workspace explicitly granted delegated write access may
// write even though it is not the owner — the only exception to the EP-117
// hard-block. A workspace never delegated must still be refused.
func TestOwnership_DelegatedWrite(t *testing.T) {
	o := Ownership{OwnerWorkspaceID: "COMP-A"}
	if o.CanWrite("COMP-B") {
		t.Fatal("non-delegated, non-owner must NOT write before delegation")
	}

	o = o.WithDelegatedWriter("COMP-B")
	if !o.IsDelegatedWriter("COMP-B") {
		t.Fatal("COMP-B should be a delegated writer after WithDelegatedWriter")
	}
	if !o.CanWrite("COMP-B") {
		t.Fatal("delegated writer must be able to write")
	}
	if !o.CanWrite("COMP-A") {
		t.Fatal("owner must still be able to write after delegation")
	}
	if o.CanWrite("COMP-C") {
		t.Fatal("workspace never delegated must NOT write")
	}

	// Idempotent: delegating the same workspace twice must not duplicate it.
	o = o.WithDelegatedWriter("COMP-B")
	if len(o.DelegatedWriters) != 1 {
		t.Fatalf("WithDelegatedWriter must be dedup-safe, got %v", o.DelegatedWriters)
	}

	// Revocation.
	o = o.WithoutDelegatedWriter("COMP-B")
	if o.CanWrite("COMP-B") {
		t.Fatal("revoked delegated writer must NOT write")
	}
	if len(o.DelegatedWriters) != 0 {
		t.Fatalf("WithoutDelegatedWriter must remove the entry, got %v", o.DelegatedWriters)
	}
}

// TestOwnership_DelegatedWriterCanRead is the regression test for the
// post-review fix (2026-08-29): a delegated writer must also be able to read
// the config it was authorized to mutate — otherwise every mutation handler
// that reads before writing (Get/who-owns/add-consumer/transfer-owner) 403s
// the delegate despite CanWrite allowing the write.
func TestOwnership_DelegatedWriterCanRead(t *testing.T) {
	o := Ownership{OwnerWorkspaceID: "COMP-A"}
	if o.CanRead("COMP-B", "ORCH") {
		t.Fatal("non-delegated, non-owner must NOT read before delegation")
	}
	o = o.WithDelegatedWriter("COMP-B")
	if !o.CanRead("COMP-B", "ORCH") {
		t.Fatal("delegated writer must be able to read after grant")
	}
	o = o.WithoutDelegatedWriter("COMP-B")
	if o.CanRead("COMP-B", "ORCH") {
		t.Fatal("revoked delegated writer must NOT read")
	}
}

// TestOwnership_DelegationRevoke_ClosesAllOpenGrants is the regression test
// for NOVO-3 (re-review, 2026-08-29): a workspace granted twice (e.g. a
// renewal) before ever being revoked accumulates 2 open DelegationGrant
// records; a single revoke must close BOTH, not just the most recent one —
// otherwise the audit trail still shows an open grant even though
// CanWrite() is false.
func TestOwnership_DelegationRevoke_ClosesAllOpenGrants(t *testing.T) {
	now := time.Now()
	o := Ownership{OwnerWorkspaceID: "COMP-A"}
	o = o.WithDelegationRecord("COMP-B", "HUMAN-1", "first grant", now)
	o = o.WithDelegationRecord("COMP-B", "HUMAN-2", "renewal", now)
	if len(o.DelegationAudit) != 2 {
		t.Fatalf("expected 2 grant records before revoke, got %d", len(o.DelegationAudit))
	}

	o = o.WithDelegationRevokeRecord("COMP-B", now)
	for i, rec := range o.DelegationAudit {
		if rec.RevokedAt == nil {
			t.Fatalf("record %d for COMP-B must be revoked, got %+v", i, rec)
		}
	}
}
