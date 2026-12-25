package agentregistry

import (
	"context"
	"log/slog"
	"os"
	"strings"
)

// A2AEnforcementMode selects how the identity gate behaves (EP-123 W2, CD-1273).
type A2AEnforcementMode int

const (
	// EnforceOff is the explicit opt-out (UKAR_A2A_ENFORCE=off): the gate is a
	// no-op — behavior is exactly as before enforcement existed. It is no longer
	// the default (EP-123 W6, CD-A2A-ENFORCE-DEFAULT); unset now means enforce.
	EnforceOff A2AEnforcementMode = iota
	// EnforceWarn logs every identity violation but never blocks — used to
	// measure the fleet baseline before turning enforcement on.
	EnforceWarn
	// EnforceEnforce blocks a caller that claims an identity with an existing
	// credential without presenting the matching secret.
	EnforceEnforce
)

func (m A2AEnforcementMode) String() string {
	switch m {
	case EnforceWarn:
		return "warn"
	case EnforceEnforce:
		return "enforce"
	default:
		return "off"
	}
}

// ParseEnforcementMode reads UKAR_A2A_ENFORCE (off|warn|enforce). Secure-by-default
// (EP-123 W6, CD-A2A-ENFORCE-DEFAULT): unset or unknown → enforce. Disabling the
// gate is now an explicit opt-out (UKAR_A2A_ENFORCE=off), never the default.
func ParseEnforcementMode(env string) A2AEnforcementMode {
	switch strings.ToLower(strings.TrimSpace(env)) {
	case "off":
		return EnforceOff
	case "warn":
		return EnforceWarn
	default:
		// "enforce", unset, or any unrecognized value: fail-secure to enforce.
		return EnforceEnforce
	}
}

// EnforcementFromEnv builds the mode from the UKAR_A2A_ENFORCE environment var.
func EnforcementFromEnv() A2AEnforcementMode {
	return ParseEnforcementMode(os.Getenv("UKAR_A2A_ENFORCE"))
}

// credentialVerifier is the subset of IdentityCredentialService the gate needs.
type credentialVerifier interface {
	Verify(ctx context.Context, workspaceID, alias, secret string) (bool, error)
	HasCredential(ctx context.Context, workspaceID, alias string) (bool, error)
}

// IdentityGate authorizes a claim to an A2A identity (workspace, alias) by the
// secret the caller presents (bearer verification against CD-1272). The decision
// is shaped by the enforcement mode: off allows all; warn logs violations but
// allows; enforce blocks. A brand-new identity (no credential yet) is always
// allowed so it can bootstrap its credential (CD-1272/1277).
type IdentityGate struct {
	mode     A2AEnforcementMode
	verifier credentialVerifier
}

// NewIdentityGate builds the gate. verifier may be nil (gate then always allows,
// used where credentials are not wired).
func NewIdentityGate(mode A2AEnforcementMode, verifier credentialVerifier) *IdentityGate {
	return &IdentityGate{mode: mode, verifier: verifier}
}

// Mode returns the configured enforcement mode.
func (g *IdentityGate) Mode() A2AEnforcementMode { return g.mode }

// HasEstablishedCredential reports whether (workspaceID, alias) already has a
// persisted identity credential (used to block remote API-key hijack of local
// UDS identities, ADR-017).
func (g *IdentityGate) HasEstablishedCredential(ctx context.Context, workspaceID, alias string) (bool, error) {
	if g == nil || g.verifier == nil || workspaceID == "" || alias == "" {
		return false, nil
	}
	return g.verifier.HasCredential(ctx, workspaceID, alias)
}

// Authorize reports whether a caller claiming (workspaceID, alias) with the given
// secret may proceed. action is used only for the warn/enforce log line.
//
// Decision table (credential exists for the identity?):
//   - no credential  → allow (bootstrap path), any mode.
//   - credential + valid secret → allow.
//   - credential + missing/invalid secret → off: allow; warn: allow + log;
//     enforce: deny.
func (g *IdentityGate) Authorize(ctx context.Context, workspaceID, alias, secret, action string) bool {
	if g.mode == EnforceOff || g.verifier == nil || workspaceID == "" || alias == "" {
		return true
	}
	has, err := g.verifier.HasCredential(ctx, workspaceID, alias)
	if err != nil {
		// Fail-open on a store error in warn; fail-closed in enforce — a storage
		// fault must not silently disable the gate when it is meant to bite.
		slog.Error("a2a gate: credential lookup failed", "action", action, "workspace", workspaceID, "alias", alias, "err", err)
		return g.mode != EnforceEnforce
	}
	if !has {
		return true // brand-new identity — allow bootstrap
	}
	ok, err := g.verifier.Verify(ctx, workspaceID, alias, secret)
	if err != nil {
		slog.Error("a2a gate: verify failed", "action", action, "workspace", workspaceID, "alias", alias, "err", err)
		return g.mode != EnforceEnforce
	}
	if ok {
		return true
	}
	// Violation: an established identity claimed without the right secret.
	if g.mode == EnforceWarn {
		slog.Warn("a2a gate: identity claim without valid credential (warn — allowed)",
			"action", action, "workspace", workspaceID, "alias", alias)
		return true
	}
	slog.Warn("a2a gate: identity claim rejected (enforce)",
		"action", action, "workspace", workspaceID, "alias", alias)
	return false
}

// AuthorizeChannel is Authorize plus the trusted-channel signal (EP-123
// W5-client-fix, CD-A2A-ANNOUNCE-UDS-TRUST). A request arriving over the
// authenticated local channel (UDS peercred) or a verified mTLS peer is
// permitted to (re)bind its identity on the BOOTSTRAP actions announce/iam
// WITHOUT presenting the secret — the channel itself is the trust anchor, the
// same one that authorizes credential-bootstrap. This resolves the ordering
// bind: announce is both the identity-discovery step (the caller only learns
// its (workspace, alias) from the response) and a gated action, so it cannot
// present a secret it can only obtain after announcing. send is unaffected: it
// is not a bootstrap and always requires a valid signature, even over the UDS.
func (g *IdentityGate) AuthorizeChannel(ctx context.Context, workspaceID, alias, secret, action string, trustedChannel bool) bool {
	if trustedChannel && (action == "announce" || action == "iam") {
		return true
	}
	return g.Authorize(ctx, workspaceID, alias, secret, action)
}
