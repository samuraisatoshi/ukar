package workerfactoryhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/workerfactory"
)

type fakeSecrets struct {
	vals map[domain.FactoryID]string
}

func (f *fakeSecrets) Get(id domain.FactoryID) (string, error) {
	if v, ok := f.vals[id]; ok {
		return v, nil
	}
	return "", domain.ErrSecretNotFound
}
func (f *fakeSecrets) Set(id domain.FactoryID, v string) error { f.vals[id] = v; return nil }
func (f *fakeSecrets) Delete(id domain.FactoryID) error        { delete(f.vals, id); return nil }

type fakeRouting struct {
	byWS map[string]domain.RoutingConfig
}

func (f *fakeRouting) Get(_ context.Context, ws string) (domain.RoutingConfig, error) {
	if c, ok := f.byWS[ws]; ok {
		return c, nil
	}
	return domain.RoutingConfig{WorkspaceID: ws, DefaultFactory: domain.FactoryNative, RoleBindings: map[string]string{}}, nil
}
func (f *fakeRouting) Save(_ context.Context, cfg domain.RoutingConfig) error {
	f.byWS[cfg.WorkspaceID] = cfg
	return nil
}

type fakeProber struct {
	secrets *fakeSecrets
}

func (f *fakeProber) ProbeAll(context.Context) []domain.FactoryStatus {
	st, _ := f.ProbeByID(context.Background(), domain.FactoryGrok)
	return []domain.FactoryStatus{
		{ID: domain.FactoryNative, DisplayName: "Native", State: domain.StateNative},
		st,
	}
}
func (f *fakeProber) ProbeByID(_ context.Context, id domain.FactoryID) (domain.FactoryStatus, error) {
	st := domain.FactoryStatus{ID: id, DisplayName: string(id), State: domain.StateCLINotFound, SupportsSDK: true}
	if v, err := f.secrets.Get(id); err == nil && v != "" {
		st.APIKeyConfigured = true
		st.KeyMasked, st.KeyFingerprint = domain.MaskFingerprint(v)
		st.State = domain.StateReadyAPIKey
	}
	return st, nil
}

func TestProviderHandlers_NeverLeakRawKeyAndScopeRouting(t *testing.T) {
	sec := &fakeSecrets{vals: map[domain.FactoryID]string{}}
	rt := &fakeRouting{byWS: map[string]domain.RoutingConfig{}}
	mux := http.NewServeMux()
	NewHandlers(&fakeProber{secrets: sec}, sec, rt).Register(mux)

	// Store API key (write-only) + workspace routing.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tools/provider.configure", strings.NewReader(
		`{"workspace_id":"ws-a","factory":"grok","api_key":"xai-super-secret-4321","default_factory":"native","reviewer_factory":"grok"}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("configure=%d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "xai-super-secret-4321") || !strings.Contains(rec.Body.String(), "...4321") {
		t.Fatalf("unexpected configure response: %s", rec.Body.String())
	}

	// List masks key and returns ws-a routing only.
	recList := httptest.NewRecorder()
	mux.ServeHTTP(recList, httptest.NewRequest(http.MethodGet, "/tools/provider.list?workspace_id=ws-a", nil))
	if recList.Code != http.StatusOK || strings.Contains(recList.Body.String(), "xai-super-secret-4321") {
		t.Fatalf("list failed or leaked key: %d %s", recList.Code, recList.Body.String())
	}
	var listBody struct {
		Routing domain.RoutingConfig `json:"routing"`
	}
	_ = json.Unmarshal(recList.Body.Bytes(), &listBody)
	if listBody.Routing.ReviewerFactory != domain.FactoryGrok {
		t.Fatalf("routing mismatch: %+v", listBody.Routing)
	}

	// Test returns ok=true when key configured.
	recTest := httptest.NewRecorder()
	mux.ServeHTTP(recTest, httptest.NewRequest(http.MethodPost, "/tools/provider.test", strings.NewReader(`{"factory":"grok"}`)))
	if recTest.Code != http.StatusOK || !strings.Contains(recTest.Body.String(), `"ok":true`) {
		t.Fatalf("test=%d %s", recTest.Code, recTest.Body.String())
	}

	// Revoke removes key cleanly.
	recRev := httptest.NewRecorder()
	mux.ServeHTTP(recRev, httptest.NewRequest(http.MethodPost, "/tools/provider.revoke", strings.NewReader(`{"factory":"grok"}`)))
	if recRev.Code != http.StatusOK {
		t.Fatalf("revoke=%d %s", recRev.Code, recRev.Body.String())
	}
	if _, err := sec.Get(domain.FactoryGrok); err == nil {
		t.Fatal("expected key to be deleted after revoke")
	}
}
