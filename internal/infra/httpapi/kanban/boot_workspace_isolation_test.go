package kbhttp

import (
	"net/http/httptest"
	"testing"
)

func TestBootWorkspaceID_IgnoresEnvVar(t *testing.T) {
	t.Setenv("UKAR_WORKSPACE_ID", "SHOULD-BE-IGNORED")

	d := NewCardTaskDecomposeHandlers(nil, nil)
	if got := d.effectiveWS(httptest.NewRequest("POST", "/", nil)); got != "" {
		t.Fatalf("CardTaskDecomposeHandlers.effectiveWS = %q, want empty", got)
	}
	v := NewCardTaskValidateHandlers(nil, nil)
	if got := v.effectiveWS(httptest.NewRequest("POST", "/", nil)); got != "" {
		t.Fatalf("CardTaskValidateHandlers.effectiveWS = %q, want empty", got)
	}
	p := NewCardTaskDispatchHandlers(nil, nil)
	if p.bootWorkspaceID != "" {
		t.Fatalf("CardTaskDispatchHandlers.bootWorkspaceID = %q, want empty", p.bootWorkspaceID)
	}
}
