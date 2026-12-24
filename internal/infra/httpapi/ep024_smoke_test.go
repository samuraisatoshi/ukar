package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// stubDeployLogSvc24 satisfies DeployLogSvc for smoke tests.
type stubDeployLogSvc24 struct{}

func (s *stubDeployLogSvc24) ListByService(_ context.Context, _, _ string) ([]deploy.Pipeline, error) {
	return nil, nil
}

// buildEP024SmokeServer registers all EP-024 new endpoints on a test mux.
func buildEP024SmokeServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	// Deploy handlers — use existing fakes from deploy_test.go.
	deployDeps := httpapi.DeployDeps{
		Manifest: &fakeDeployManifestSvc{},
		Gate:     &fakeDeployGateSvc{},
		Log:      &stubDeployLogSvc24{},
	}
	httpapi.NewDeployHandlers(deployDeps).Register(mux)

	// IaC handlers — fence-audit, mutable-fields-audit, state-bootstrap are
	// pure filesystem ops; no service deps needed for smoke (400 on empty body).
	httpapi.NewIaCHandlers(httpapi.IaCDeps{}).Register(mux)

	return httptest.NewServer(mux)
}

// TestEP024SmokeAllEndpoints verifies all 13 EP-024 new endpoints return non-500.
// An empty-body POST triggers 400 (missing required field) — never 500.
func TestEP024SmokeAllEndpoints(t *testing.T) {
	srv := buildEP024SmokeServer(t)
	defer srv.Close()

	endpoints := []string{
		// CD-192: deploy-preflight
		"/tools/deploy.preflight",
		// CD-193: log observability
		"/tools/deploy.log-list",
		"/tools/deploy.log-parse",
		"/tools/deploy.log-assess",
		// CD-194: migrate-scan + iac state-bootstrap
		"/tools/deploy.migrate-scan",
		"/tools/iac.state-bootstrap",
		// CD-195: IaC guard audits
		"/tools/iac.fence-audit",
		"/tools/iac.mutable-fields-audit",
		// CD-196: manifest extras + infra-verify
		"/tools/deploy.manifest-group-list",
		"/tools/deploy.manifest-group-show",
		"/tools/deploy.manifest-sync",
		"/tools/deploy.manifest-target-set",
		"/tools/deploy.infra-verify",
	}

	if len(endpoints) != 13 {
		t.Fatalf("endpoint count: want 13, got %d", len(endpoints))
	}

	for _, ep := range endpoints {
		smokePost(t, srv.URL, ep)
	}
}
