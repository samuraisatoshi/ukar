package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// buildEP025SmokeServer registers all EP-025 new endpoints on a test mux.
// All new handlers are pure filesystem ops (no service deps beyond DeployDeps
// for manifest-env-var-scan, which fires 400 before any Manifest call).
func buildEP025SmokeServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	// IaC handlers — workspace CRUD, pipeline gen, viz, config-schema are all
	// filesystem-only; IaCDeps zero value is safe (400 fires on empty body).
	httpapi.NewIaCHandlers(httpapi.IaCDeps{}).Register(mux)

	// Deploy handlers — manifest-env-var-scan needs Manifest for Get, but
	// validation (missing service) fires before any service call on empty body.
	httpapi.NewDeployHandlers(httpapi.DeployDeps{
		Manifest: &fakeDeployManifestSvc{},
	}).Register(mux)

	return httptest.NewServer(mux)
}

// TestEP025SmokeAllEndpoints verifies all 11 EP-025 new endpoints return non-500.
func TestEP025SmokeAllEndpoints(t *testing.T) {
	srv := buildEP025SmokeServer(t)
	defer srv.Close()

	endpoints := []string{
		// CD-199: IaC workspace CRUD
		"/tools/iac.workspace-new",
		"/tools/iac.workspace-list",
		"/tools/iac.workspace-select",
		"/tools/iac.workspace-delete",
		// CD-200: ADO pipeline generation
		"/tools/iac.pipeline-generate-ado",
		// CD-201: extra viz
		"/tools/iac.viz-consumer-map",
		"/tools/iac.viz-publish-all",
		// CD-202: config schema governance
		"/tools/iac.config-schema-init",
		"/tools/iac.config-schema-sync",
		"/tools/iac.config-dependency-map",
		// CD-203: env-var scan
		"/tools/deploy.manifest-env-var-scan",
	}

	if len(endpoints) != 11 {
		t.Fatalf("endpoint count: want 11, got %d", len(endpoints))
	}

	for _, ep := range endpoints {
		smokePost(t, srv.URL, ep)
	}
}
