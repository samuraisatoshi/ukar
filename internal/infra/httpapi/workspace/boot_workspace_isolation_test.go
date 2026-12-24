package wshttp

import (
	"net/http/httptest"
	"testing"
)

func TestBootWorkspaceID_IgnoresEnvVar(t *testing.T) {
	t.Setenv("UKAR_WORKSPACE_ID", "SHOULD-BE-IGNORED")

	wt := NewWorktreeHandlers(nil, nil)
	if got := wt.effectiveWS(httptest.NewRequest("POST", "/", nil)); got != "" {
		t.Fatalf("WorktreeHandlers.effectiveWS = %q, want empty", got)
	}
	co := NewContextOwnershipHandlers()
	if co.bootWorkspaceID != "" {
		t.Fatalf("ContextOwnershipHandlers.bootWorkspaceID = %q, want empty", co.bootWorkspaceID)
	}
}
