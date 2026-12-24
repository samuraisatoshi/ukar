package agentregistry

import (
	"testing"
)

func TestHMACForSession_Deterministic(t *testing.T) {
	sig1 := HMACForSession("sess-1", "token-abc", "hello world")
	sig2 := HMACForSession("sess-1", "token-abc", "hello world")
	if sig1 != sig2 {
		t.Errorf("expected deterministic output, got %q and %q", sig1, sig2)
	}
	if sig1 == "" {
		t.Error("expected non-empty signature")
	}
}

func TestVerifyHMAC_Valid(t *testing.T) {
	sig := HMACForSession("sess-1", "token-abc", "hello world")
	if !VerifyHMAC("sess-1", "token-abc", "hello world", sig) {
		t.Error("expected valid signature to verify")
	}
}

func TestVerifyHMAC_Invalid(t *testing.T) {
	if VerifyHMAC("sess-1", "token-abc", "hello world", "deadbeef") {
		t.Error("expected invalid signature to fail")
	}
}

func TestVerifyHMAC_TamperedPayload(t *testing.T) {
	sig := HMACForSession("sess-1", "token-abc", "hello world")
	if VerifyHMAC("sess-1", "token-abc", "hello WORLD", sig) {
		t.Error("expected tampered payload to fail verification")
	}
}
