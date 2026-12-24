// CD-AGENT-CONTEXT-RESOURCE-T01: HTTP-level coverage for
// kanban.agent-context-resolve — reuses apFakeCards/apFakeRepo
// (agent_profile_test.go), alFakeArtifactRepo (artifact_ledger_test.go) and
// fakeAuthorizer (authwrite_test.go), never redefined.
package kbhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	acapp "github.com/samuraisatoshi/ukar/internal/app/agentcontext"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentcontext"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func newAgentContextResourceTestServer(t *testing.T, bootWS string, authz WorkspaceAuthorizer) (*httptest.Server, *acapp.LedgerService) {
	t.Helper()
	cards := &apFakeCards{cards: map[string]kanban.Card{"CD-1": {ID: "CD-1", EpicID: "EP-1"}}}
	profileRepo := newAPFakeRepo()
	profileRepo.epics["EP-1"] = domain.EpicAgentProfile{EpicID: "EP-1", Donts: []string{"no hardcoded industry enum"}}
	profileSvc := acapp.NewProfileService(profileRepo, cards, realClock{})

	ledgerSvc := acapp.NewLedgerService(newALFakeRepo(), cards, realClock{})

	h := NewAgentContextResourceHandlers(
		func(string) *acapp.ProfileService { return profileSvc },
		func(string) *acapp.LedgerService { return ledgerSvc },
		bootWS,
	).WithAuthorizer(authz)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux), ledgerSvc
}

func postWithWorkspace(t *testing.T, url, header, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if header != "" {
		req.Header.Set("X-Ukar-Workspace", header)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	return resp
}

func TestAgentContextResolve_Epic_HappyPath(t *testing.T) {
	srv, _ := newAgentContextResourceTestServer(t, "WS-BOOT", nil)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/kanban.agent-context-resolve", "application/json",
		bytes.NewBufferString(`{"kind":"epic","epic_id":"EP-1"}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var got agentContextResolveResp
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Kind != "epic" {
		t.Fatalf("Kind = %q, want epic", got.Kind)
	}
	if len(got.Artifacts) != 0 {
		t.Fatalf("Artifacts = %v, want empty for kind=epic", got.Artifacts)
	}
}

func TestAgentContextResolve_Card_HappyPath_IncludesArtifacts(t *testing.T) {
	srv, ledgerSvc := newAgentContextResourceTestServer(t, "WS-BOOT", nil)
	defer srv.Close()
	if err := ledgerSvc.Record(context.Background(), "CD-1", []string{"a.go", "b.go"}); err != nil {
		t.Fatalf("seed artifacts: %v", err)
	}

	resp, err := http.Post(srv.URL+"/tools/kanban.agent-context-resolve", "application/json",
		bytes.NewBufferString(`{"kind":"card","card_id":"CD-1"}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var got agentContextResolveResp
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Kind != "card" {
		t.Fatalf("Kind = %q, want card", got.Kind)
	}
	if len(got.Artifacts) != 2 {
		t.Fatalf("Artifacts = %v, want 2 paths", got.Artifacts)
	}
}

func TestAgentContextResolve_MissingKind(t *testing.T) {
	srv, _ := newAgentContextResourceTestServer(t, "WS-BOOT", nil)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/kanban.agent-context-resolve", "application/json", bytes.NewBufferString(`{}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestAgentContextResolve_EpicMissingEpicID(t *testing.T) {
	srv, _ := newAgentContextResourceTestServer(t, "WS-BOOT", nil)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/kanban.agent-context-resolve", "application/json", bytes.NewBufferString(`{"kind":"epic"}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestAgentContextResolve_CardMissingCardID(t *testing.T) {
	srv, _ := newAgentContextResourceTestServer(t, "WS-BOOT", nil)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/kanban.agent-context-resolve", "application/json", bytes.NewBufferString(`{"kind":"card"}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestAgentContextResolve_InvalidKind(t *testing.T) {
	srv, _ := newAgentContextResourceTestServer(t, "WS-BOOT", nil)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/kanban.agent-context-resolve", "application/json", bytes.NewBufferString(`{"kind":"bogus"}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestAgentContextResolve_SameWorkspace_Ok(t *testing.T) {
	srv, _ := newAgentContextResourceTestServer(t, "WS-BOOT", fakeAuthorizer{allow: map[string]bool{}})
	defer srv.Close()

	resp := postWithWorkspace(t, srv.URL+"/tools/kanban.agent-context-resolve", "WS-BOOT", `{"kind":"epic","epic_id":"EP-1"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
}

func TestAgentContextResolve_AuthorizedGroup_Ok(t *testing.T) {
	authz := fakeAuthorizer{allow: map[string]bool{"WS-BOOT->WS-TARGET": true}}
	srv, _ := newAgentContextResourceTestServer(t, "WS-BOOT", authz)
	defer srv.Close()

	resp := postWithWorkspace(t, srv.URL+"/tools/kanban.agent-context-resolve", "WS-BOOT",
		`{"kind":"epic","epic_id":"EP-1","workspace_id":"WS-TARGET"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
}

func TestAgentContextResolve_UnauthorizedGroup_Forbidden(t *testing.T) {
	authz := fakeAuthorizer{allow: map[string]bool{}}
	srv, _ := newAgentContextResourceTestServer(t, "WS-BOOT", authz)
	defer srv.Close()

	resp := postWithWorkspace(t, srv.URL+"/tools/kanban.agent-context-resolve", "WS-BOOT",
		`{"kind":"epic","epic_id":"EP-1","workspace_id":"WS-TARGET"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("want 403, got %d", resp.StatusCode)
	}
}

func TestAgentContextResolve_UnresolvableActor_Forbidden(t *testing.T) {
	authz := fakeAuthorizer{allow: map[string]bool{}}
	srv, _ := newAgentContextResourceTestServer(t, "", authz)
	defer srv.Close()

	resp := postWithWorkspace(t, srv.URL+"/tools/kanban.agent-context-resolve", "",
		`{"kind":"epic","epic_id":"EP-1","workspace_id":"WS-TARGET"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("want 403, got %d", resp.StatusCode)
	}
}
