package agentregistry

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
)

// ErrEmptySecret is returned by DeriveInstanceToken when secret is empty.
// Deriving a token from an empty HMAC key is the same degenerate case
// agent.health's SEC-019 fail-closed guard already protects against on the
// direct-secret path (the sha256("")==sha256("") bypass) — this makes the
// same guarantee structural on the derived-token path too, instead of
// relying solely on every caller already gating on tokenConfigured before
// reaching this function (a review finding: that ordering guard is correct
// today but not enforced by the function's own contract).
var ErrEmptySecret = errors.New("agentregistry: cannot derive instance token from an empty secret")

// DeriveInstanceToken derives a per-instance authentication token from the
// shared UKAR_AGENT_TOKEN secret via HMAC-SHA256(secret, instanceID)
// (CD-A2A-SELF-REGISTRATION). A freshly spawned agent process can present
// this token to agent.health to prove its identity without ever being
// handed the raw shared secret itself — only the derived, instance-bound
// value. Deterministic and stateless: both the minting side (at spawn time,
// CD-A2A-PROCESS-SUPERVISOR) and the verifying side (agent.health) compute
// it independently from the same secret + instanceID, no token storage
// needed.
//
// This is additive to, not a replacement for, the existing global-secret
// comparison in agent.health — presenting the raw shared secret directly
// continues to work exactly as before.
func DeriveInstanceToken(secret []byte, instanceID string) (string, error) {
	if len(secret) == 0 {
		return "", ErrEmptySecret
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(instanceID))
	return hex.EncodeToString(mac.Sum(nil)), nil
}
