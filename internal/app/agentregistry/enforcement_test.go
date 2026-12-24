package agentregistry

import (
	"context"
	"testing"
)

// stubVerifier is a controllable credentialVerifier for gate tests.
type stubVerifier struct {
	has    bool
	valid  bool
	hasErr error
	verErr error
}

func (s stubVerifier) HasCredential(_ context.Context, _, _ string) (bool, error) {
	return s.has, s.hasErr
}
func (s stubVerifier) Verify(_ context.Context, _, _, _ string) (bool, error) {
	return s.valid, s.verErr
}

// CD-A2A-ENFORCE-DEFAULT: mode parsing is secure-by-default — unset/unknown is
// enforce; only an explicit "off" disables the gate.
func TestParseEnforcementMode(t *testing.T) {
	cases := map[string]A2AEnforcementMode{
		"":        EnforceEnforce,
		"off":     EnforceOff,
		"garbage": EnforceEnforce,
		"warn":    EnforceWarn,
		"WARN":    EnforceWarn,
		"enforce": EnforceEnforce,
	}
	for in, want := range cases {
		if got := ParseEnforcementMode(in); got != want {
			t.Fatalf("ParseEnforcementMode(%q) = %v, want %v", in, got, want)
		}
	}
}

// CD-1273 AC2/AC3: the gate decision table across modes and credential states.
func TestIdentityGate_Authorize(t *testing.T) {
	ctx := context.Background()

	// AC3: a brand-new identity (no credential) is always allowed, even in enforce.
	if !NewIdentityGate(EnforceEnforce, stubVerifier{has: false}).Authorize(ctx, "WS", "a", "", "announce") {
		t.Fatal("new identity must be allowed (bootstrap) even in enforce")
	}

	// Off: always allowed, even with an established identity and no secret.
	if !NewIdentityGate(EnforceOff, stubVerifier{has: true, valid: false}).Authorize(ctx, "WS", "a", "", "announce") {
		t.Fatal("off mode must allow all")
	}

	// Established identity + valid secret → allowed in every active mode.
	if !NewIdentityGate(EnforceEnforce, stubVerifier{has: true, valid: true}).Authorize(ctx, "WS", "a", "s", "send") {
		t.Fatal("valid secret must be allowed")
	}

	// Established identity + invalid secret → warn allows, enforce denies.
	if !NewIdentityGate(EnforceWarn, stubVerifier{has: true, valid: false}).Authorize(ctx, "WS", "a", "bad", "send") {
		t.Fatal("warn must allow (log only)")
	}
	if NewIdentityGate(EnforceEnforce, stubVerifier{has: true, valid: false}).Authorize(ctx, "WS", "a", "bad", "send") {
		t.Fatal("enforce must deny an established identity claimed with an invalid secret")
	}

	// nil verifier or empty identity → allow (gate not applicable).
	if !NewIdentityGate(EnforceEnforce, nil).Authorize(ctx, "WS", "a", "", "send") {
		t.Fatal("nil verifier must allow")
	}
	if !NewIdentityGate(EnforceEnforce, stubVerifier{has: true}).Authorize(ctx, "", "", "", "send") {
		t.Fatal("empty identity must allow (nothing to gate)")
	}
}

// CD-1273: on a store error the gate fails-closed in enforce and fails-open in warn
// — a storage fault must not silently disable enforcement.
func TestIdentityGate_StoreErrorFailsClosedInEnforce(t *testing.T) {
	ctx := context.Background()
	boom := context.DeadlineExceeded

	if NewIdentityGate(EnforceEnforce, stubVerifier{hasErr: boom}).Authorize(ctx, "WS", "a", "s", "send") {
		t.Fatal("enforce must fail-closed on a credential lookup error")
	}
	if !NewIdentityGate(EnforceWarn, stubVerifier{hasErr: boom}).Authorize(ctx, "WS", "a", "s", "send") {
		t.Fatal("warn must fail-open on a credential lookup error")
	}
}

// CD-A2A-ANNOUNCE-UDS-TRUST: a request over the trusted channel (UDS peercred /
// mTLS) may (re)bind its identity on the bootstrap actions announce/iam without a
// secret, even in enforce — the channel is the anchor. send is never exempted.
func TestIdentityGate_AuthorizeChannel(t *testing.T) {
	ctx := context.Background()

	// Established identity, no secret, but trusted channel → announce/iam allowed
	// in enforce (bootstrap-path claim over the authenticated channel).
	g := NewIdentityGate(EnforceEnforce, stubVerifier{has: true, valid: false})
	if !g.AuthorizeChannel(ctx, "WS", "a", "", "announce", true) {
		t.Fatal("trusted-channel announce must be allowed to rebind without a secret")
	}
	if !g.AuthorizeChannel(ctx, "WS", "a", "", "iam", true) {
		t.Fatal("trusted-channel iam must be allowed to rebind without a secret")
	}

	// Same identity over an UNtrusted channel (TCP loopback) without the secret →
	// denied in enforce. The trusted bypass must not leak to the untrusted path.
	if g.AuthorizeChannel(ctx, "WS", "a", "", "announce", false) {
		t.Fatal("untrusted announce with an established identity and no secret must be denied in enforce")
	}

	// send is never exempted by the channel: even trusted, an invalid secret is denied.
	if g.AuthorizeChannel(ctx, "WS", "a", "bad", "send", true) {
		t.Fatal("send must require a valid secret even over the trusted channel")
	}

	// The trusted bypass is inert for a valid secret (delegates to Authorize).
	ok := NewIdentityGate(EnforceEnforce, stubVerifier{has: true, valid: true})
	if !ok.AuthorizeChannel(ctx, "WS", "a", "s", "send", false) {
		t.Fatal("valid secret must still be allowed via AuthorizeChannel")
	}
}
