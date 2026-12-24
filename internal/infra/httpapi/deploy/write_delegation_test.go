package deployhttp

// write_delegation_test.go — Decision D (2026-08-29): deploy.manifest-set-write-
// delegation must refuse anything but an explicit human-approved grant, must
// 404 an unknown delegate workspace when a checker is wired, and must forward
// grant/revoke correctly. The EP-117 authz bypass itself (no checkWrite call)
// is covered by authz_manifest_test.go; this file tests the handler's own
// validation, independent of the authz decorator (Manifest is used directly,
// bypassing ManifestFactory).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// delegationSpyManifestSvc records the SetWriteDelegation call so tests can
// assert both whether it happened and with which arguments. Get reports a
// not-found manifest by default, or a platform-owned one when platformOwned
// is set — the handler's pre-check probes Get before delegating.
type delegationSpyManifestSvc struct {
	DeployManifestSvc
	called        bool
	service       string
	delWs         string
	grant         bool
	platformOwned bool
	getErr        error // when set, Get returns this instead of ErrNotFound/platform-owned
	grantedBy     string
	justification string
}

func (f *delegationSpyManifestSvc) Get(_ context.Context, service string, _ deploy.Env) (deploy.Manifest, error) {
	if f.getErr != nil {
		return deploy.Manifest{}, f.getErr
	}
	if f.platformOwned {
		return deploy.Manifest{Service: service, Ownership: shared.Ownership{PlatformOwned: true}}, nil
	}
	return deploy.Manifest{}, deploy.ErrNotFound
}

func (f *delegationSpyManifestSvc) SetWriteDelegation(_ context.Context, service string, _ deploy.Env, delegateWorkspaceID string, grant bool, grantedBy, justification string) (deploy.Manifest, error) {
	f.called = true
	f.service = service
	f.delWs = delegateWorkspaceID
	f.grant = grant
	f.grantedBy = grantedBy
	f.justification = justification
	return deploy.Manifest{Service: service}, nil
}

// fakeWorkspaceExistence reports existence per a fixed set membership.
type fakeWorkspaceExistence struct{ known map[string]bool }

func (f fakeWorkspaceExistence) Exists(_ context.Context, id string) (bool, error) {
	return f.known[id], nil
}

func postWriteDelegation(spy *delegationSpyManifestSvc, we WorkspaceExistence, body string) *httptest.ResponseRecorder {
	h := NewDeployHandlers(DeployDeps{Manifest: spy, WorkspaceExistence: we})
	r := httptest.NewRequest("POST", "/tools/deploy.manifest-set-write-delegation", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.handleManifestSetWriteDelegation(w, r)
	return w
}

func TestWriteDelegation_RejectsMissingFields(t *testing.T) {
	cases := []string{
		`{"delegate_workspace_id":"acme-api","justification":"x","by_human":true}`, // no service
		`{"service":"svc","justification":"x","by_human":true}`,                    // no delegate_workspace_id
		`{"service":"svc","delegate_workspace_id":"acme-api","by_human":true}`,     // no justification
	}
	for _, body := range cases {
		spy := &delegationSpyManifestSvc{}
		w := postWriteDelegation(spy, nil, body)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d (body=%s)", w.Code, w.Body.String())
		}
		if spy.called {
			t.Fatal("SetWriteDelegation must NOT be called when required fields are missing")
		}
	}
}

func TestWriteDelegation_RejectsWithoutByHuman(t *testing.T) {
	spy := &delegationSpyManifestSvc{}
	body := `{"service":"svc","delegate_workspace_id":"acme-api","justification":"x","by_human":false}`
	w := postWriteDelegation(spy, nil, body)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d (body=%s)", w.Code, w.Body.String())
	}
	if spy.called {
		t.Fatal("SetWriteDelegation must NOT be called without by_human=true")
	}
}

func TestWriteDelegation_404sUnknownDelegateWorkspace(t *testing.T) {
	spy := &delegationSpyManifestSvc{}
	we := fakeWorkspaceExistence{known: map[string]bool{"BACK-END": true}}
	body := `{"service":"svc","delegate_workspace_id":"GHOST-WS","justification":"x","by_human":true}`
	w := postWriteDelegation(spy, we, body)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d (body=%s)", w.Code, w.Body.String())
	}
	if spy.called {
		t.Fatal("SetWriteDelegation must NOT be called for an unknown delegate workspace")
	}
}

func TestWriteDelegation_GrantsByDefault(t *testing.T) {
	spy := &delegationSpyManifestSvc{}
	we := fakeWorkspaceExistence{known: map[string]bool{"acme-api": true}}
	body := `{"service":"svc","delegate_workspace_id":"acme-api","justification":"owner unavailable","by_human":true}`
	w := postWriteDelegation(spy, we, body)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", w.Code, w.Body.String())
	}
	if !spy.called || !spy.grant || spy.delWs != "acme-api" {
		t.Fatalf("expected a grant call for acme-api, got called=%v grant=%v delWs=%q", spy.called, spy.grant, spy.delWs)
	}
}

func TestWriteDelegation_RevokesWhenGrantFalse(t *testing.T) {
	spy := &delegationSpyManifestSvc{}
	we := fakeWorkspaceExistence{known: map[string]bool{"acme-api": true}}
	body := `{"service":"svc","delegate_workspace_id":"acme-api","justification":"done","by_human":true,"grant":false}`
	w := postWriteDelegation(spy, we, body)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", w.Code, w.Body.String())
	}
	if !spy.called || spy.grant {
		t.Fatalf("expected a revoke call (grant=false), got called=%v grant=%v", spy.called, spy.grant)
	}
}

// TestWriteDelegation_NotifiesWithoutEmptyRecipient is the regression test for
// the post-review fix (2026-08-29): a legacy-unowned manifest has
// OwnerWorkspaceID=="" (a case authorizeMutation/CanRead explicitly support),
// and the notifier must never receive that empty string as a recipient.
func TestWriteDelegation_NotifiesWithoutEmptyRecipient(t *testing.T) {
	spy := &delegationSpyManifestSvc{} // SetWriteDelegation returns Manifest{Service: ...} → OwnerWorkspaceID == ""
	notifier := &spyNotifier{}
	we := fakeWorkspaceExistence{known: map[string]bool{"acme-api": true}}
	h := NewDeployHandlers(DeployDeps{Manifest: spy, WorkspaceExistence: we, Notifier: notifier})
	body := `{"service":"legacy","delegate_workspace_id":"acme-api","justification":"x","by_human":true}`
	r := httptest.NewRequest("POST", "/tools/deploy.manifest-set-write-delegation", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.handleManifestSetWriteDelegation(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", w.Code, w.Body.String())
	}
	if !notifier.fired {
		t.Fatal("notifier must fire")
	}
	for _, c := range notifier.consumers {
		if c == "" {
			t.Fatalf("notifier must never receive an empty recipient, got %v", notifier.consumers)
		}
	}
	if len(notifier.consumers) != 1 || notifier.consumers[0] != "acme-api" {
		t.Fatalf("expected only the delegate as recipient, got %v", notifier.consumers)
	}
}

// whoOwnsFakeManifestSvc is a minimal fake exposing a fixed manifest via Get,
// for testing deploy.manifest-who-owns' response shape.
type whoOwnsFakeManifestSvc struct {
	DeployManifestSvc
	manifest deploy.Manifest
}

func (f whoOwnsFakeManifestSvc) Get(_ context.Context, _ string, _ deploy.Env) (deploy.Manifest, error) {
	return f.manifest, nil
}

// TestWhoOwns_ExposesDelegatedWriters is the regression test for the
// post-review fix (2026-08-29, MINOR #8): an emergency write delegation
// (Decision D) has no expiration, so it must stay visible via who-owns —
// otherwise a forgotten grant becomes an invisible permanent privilege.
func TestWhoOwns_ExposesDelegatedWriters(t *testing.T) {
	svc := whoOwnsFakeManifestSvc{manifest: deploy.Manifest{
		Service: "api", Env: "prod",
		Ownership: shared.Ownership{OwnerWorkspaceID: "BACK-END", DelegatedWriters: []string{"acme-api"}},
	}}
	h := NewDeployHandlers(DeployDeps{Manifest: svc})
	r := httptest.NewRequest("POST", "/tools/deploy.manifest-who-owns", strings.NewReader(`{"service":"api","env":"prod"}`))
	w := httptest.NewRecorder()
	h.handleManifestWhoOwns(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", w.Code, w.Body.String())
	}
	var got ownershipView
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(got.DelegatedWriters) != 1 || got.DelegatedWriters[0] != "acme-api" {
		t.Fatalf("who-owns must expose delegated_writers, got %+v", got)
	}
}

// TestWriteDelegation_SurfacesGetErrorExplicitly is the regression test for
// NOVO-4 (re-review, 2026-08-29): a Get error OTHER than not-found (e.g. a
// future 403 from CanRead, or a transient repo failure) must be surfaced
// immediately, not silently ignored and fallen through to the grant path.
func TestWriteDelegation_SurfacesGetErrorExplicitly(t *testing.T) {
	spy := &delegationSpyManifestSvc{getErr: errors.New("boom")}
	we := fakeWorkspaceExistence{known: map[string]bool{"acme-api": true}}
	body := `{"service":"svc","delegate_workspace_id":"acme-api","justification":"x","by_human":true}`
	w := postWriteDelegation(spy, we, body)
	if w.Code == http.StatusOK {
		t.Fatalf("a non-not-found Get error must not fall through to a successful grant, got 200 (body=%s)", w.Body.String())
	}
	if spy.called {
		t.Fatal("SetWriteDelegation must NOT be called when the pre-check Get errors")
	}
}

// TestWriteDelegation_RejectsPlatformOwned is the regression test for the
// post-review fix (2026-08-29): delegating write on a platform-owned config
// must be rejected loudly (422), not silently persisted as an inert grant —
// checkWrite short-circuits on PlatformOwned before ever consulting
// DelegatedWriters, so the delegate would never actually gain write access.
func TestWriteDelegation_RejectsPlatformOwned(t *testing.T) {
	spy := &delegationSpyManifestSvc{platformOwned: true}
	we := fakeWorkspaceExistence{known: map[string]bool{"acme-api": true}}
	body := `{"service":"shared-vpc","delegate_workspace_id":"acme-api","justification":"x","by_human":true}`
	w := postWriteDelegation(spy, we, body)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d (body=%s)", w.Code, w.Body.String())
	}
	if spy.called {
		t.Fatal("SetWriteDelegation must NOT be called for a platform-owned config")
	}
}
