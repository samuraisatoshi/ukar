package deployhttp

// manifest_save_test.go — CD-1168: deploy.manifest-save must decode the manifest
// from the "manifest" wrapper key (snake_case manifestDTO) and reject empty
// service/env instead of silently persisting an empty manifest.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// saveSpyManifestSvc records the manifest passed to Save so tests can assert both
// whether persistence happened and what was persisted. Embedding the interface
// keeps every other method nil (panics if called), so the fake stays honest.
type saveSpyManifestSvc struct {
	DeployManifestSvc
	saved    *deploy.Manifest
	existing *deploy.Manifest // when set, Get returns it (simulates an existing owned manifest)
}

func (f *saveSpyManifestSvc) Save(_ context.Context, m deploy.Manifest) error {
	f.saved = &m
	return nil
}

// Get lets the EP-117 authz decorator probe for an existing manifest. Unless a
// test sets f.existing, it reports "not found" so a save is treated as a create.
func (f *saveSpyManifestSvc) Get(_ context.Context, _ string, _ deploy.Env) (deploy.Manifest, error) {
	if f.existing != nil {
		return *f.existing, nil
	}
	return deploy.Manifest{}, deploy.ErrNotFound
}

func postManifestSave(t *testing.T, spy *saveSpyManifestSvc, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := NewDeployHandlers(DeployDeps{Manifest: spy})
	r := httptest.NewRequest("POST", "/tools/deploy.manifest-save", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.handleManifestSave(w, r)
	return w
}

func TestManifestSave_RejectsEmptyServiceOrEnv(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"empty wrapper", `{"manifest":{}}`},
		{"missing wrapper", `{"service":"client-portal","env":"staging"}`}, // flat form no longer maps
		{"empty service", `{"manifest":{"env":"dev"}}`},
		{"empty env", `{"manifest":{"service":"client-portal"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spy := &saveSpyManifestSvc{}
			w := postManifestSave(t, spy, tc.body)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("want 400, got %d (body=%s)", w.Code, w.Body.String())
			}
			if spy.saved != nil {
				t.Fatalf("Save must NOT be called when service/env empty; got %+v", *spy.saved)
			}
		})
	}
}

func TestManifestSave_DecodesWrappedManifest(t *testing.T) {
	spy := &saveSpyManifestSvc{}
	body := `{"manifest":{"service":"client-portal","env":"staging","workload_type":"static-site","env_vars":[{"key":"API_URL","value":"https://api"}]}}`
	w := postManifestSave(t, spy, body)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", w.Code, w.Body.String())
	}
	if spy.saved == nil {
		t.Fatal("Save must be called for a valid wrapped manifest")
	}
	got := *spy.saved
	if got.Service != "client-portal" || string(got.Env) != "staging" {
		t.Fatalf("service/env not decoded: service=%q env=%q", got.Service, got.Env)
	}
	if got.WorkloadType != deploy.WorkloadStaticSite {
		t.Fatalf("workload_type not decoded: got %q", got.WorkloadType)
	}
	if len(got.EnvVars) != 1 || got.EnvVars[0].Key != "API_URL" {
		t.Fatalf("env_vars not decoded: %+v", got.EnvVars)
	}
	var ok bool
	if err := json.NewDecoder(w.Body).Decode(&ok); err != nil || !ok {
		t.Fatalf("response should be true; err=%v ok=%v", err, ok)
	}
}

func TestManifestSave_RejectsUnknownWorkloadType(t *testing.T) {
	spy := &saveSpyManifestSvc{}
	body := `{"manifest":{"service":"api","env":"dev","workload_type":"bogus"}}`
	w := postManifestSave(t, spy, body)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d (body=%s)", w.Code, w.Body.String())
	}
	if spy.saved != nil {
		t.Fatal("Save must NOT be called for an invalid workload_type")
	}
}
