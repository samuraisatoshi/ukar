package agentregistry

import (
	"testing"
	"time"
)

func baseEnvelope() *MessageEnvelope {
	return &MessageEnvelope{
		SenderSession:   "session-abc",
		SenderWorkspace: "ws-1",
		MessageType:     MsgTypeData,
		Scope:           ScopeIntra,
		Payload:         "hello",
		SentAt:          time.Now(),
	}
}

func TestValidate_ValidData(t *testing.T) {
	if err := baseEnvelope().Validate(); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

func TestValidate_InvalidMessageType(t *testing.T) {
	e := baseEnvelope()
	e.MessageType = "unknown"
	if err := e.Validate(); err != ErrInvalidMessageType {
		t.Fatalf("expected ErrInvalidMessageType, got %v", err)
	}
}

func TestValidate_InvalidScope(t *testing.T) {
	e := baseEnvelope()
	e.Scope = "global"
	if err := e.Validate(); err != ErrInvalidScope {
		t.Fatalf("expected ErrInvalidScope, got %v", err)
	}
}

func TestValidate_CrossArtifactUnqualified(t *testing.T) {
	e := baseEnvelope()
	e.Scope = ScopeCross
	e.Artifacts = []string{"vault://KB/file.md"} // missing workspace segment
	if err := e.Validate(); err == nil {
		t.Fatal("expected error for unqualified cross-workspace vault ref, got nil")
	}
}

func TestValidate_CrossArtifactQualified(t *testing.T) {
	e := baseEnvelope()
	e.Scope = ScopeCross
	e.Artifacts = []string{"vault://ws-1/KB/file.md"} // workspace present
	if err := e.Validate(); err != nil {
		t.Fatalf("expected nil for qualified vault ref, got %v", err)
	}
}
