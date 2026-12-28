package syshttp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeAIConfigPort struct {
	lastRoles AIConfigBatchRoleReq
	lastProv  AIConfigProviderPatch
}

func (f *fakeAIConfigPort) Inspect(_ context.Context, _ string) (any, bool, error) {
	return map[string]any{"valid": true}, true, nil
}
func (f *fakeAIConfigPort) SetRoles(_ context.Context, req AIConfigBatchRoleReq) (any, error) {
	f.lastRoles = req
	return map[string]any{"ok": true, "roles": len(req.Roles)}, nil
}
func (f *fakeAIConfigPort) SetProvider(_ context.Context, req AIConfigProviderPatch) (any, error) {
	f.lastProv = req
	return map[string]any{"ok": true, "name": req.Name}, nil
}

func TestAIConfigHandlers_BatchRolesAndInlineSecretRejected(t *testing.T) {
	port := &fakeAIConfigPort{}
	mux := http.NewServeMux()
	NewAIConfigHandlers(port).Register(mux)

	// Batch heterogeneous roles succeed.
	body := `{"roles":{"simple":{"role":"simple","provider":"opencode-api","model":"m-a"},"antagonist":{"role":"antagonist","provider":"grok-bot","model":"m-b"}}}`
	req := httptest.NewRequest(http.MethodPost, "/tools/ai-config.set-role", bytes.NewBufferString(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(port.lastRoles.Roles) != 2 {
		t.Fatalf("set-role got status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Inline api_key rejected with 400.
	badProv := `{"name":"grok-bot","kind":"xai_responses","api_key":"secret-bad"}`
	req = httptest.NewRequest(http.MethodPost, "/tools/ai-config.set-provider", bytes.NewBufferString(badProv))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "inline api_key is forbidden") {
		t.Fatalf("expected 400 inline secret rejection, got status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Empty body get/validate succeed.
	for _, ep := range []string{"/tools/ai-config.get", "/tools/ai-config.validate"} {
		req = httptest.NewRequest(http.MethodPost, ep, nil)
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s got status=%d body=%s", ep, rec.Code, rec.Body.String())
		}
	}
}
