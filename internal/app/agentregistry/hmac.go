package agentregistry

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

// HMACForSession derives a per-session signing key and computes
// the HMAC-SHA256 signature for the given payload.
func HMACForSession(sessionID, apiToken, payload string) string {
	key := hmac.New(sha256.New, []byte(apiToken))
	key.Write([]byte(sessionID))
	signingKey := key.Sum(nil)

	mac := hmac.New(sha256.New, signingKey)
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyHMAC reports whether sig matches the expected HMAC for the given data string.
func VerifyHMAC(sessionID, apiToken, data, sig string) bool {
	expected := HMACForSession(sessionID, apiToken, data)
	return hmac.Equal([]byte(expected), []byte(sig))
}

// VerifyEnvelopeHMAC verifies the signature over the canonical envelope digest (CD-982).
func VerifyEnvelopeHMAC(e *MessageEnvelope, apiToken string) bool {
	return VerifyHMAC(e.SenderSession, apiToken, e.SigningCanonical(), e.Signature)
}
