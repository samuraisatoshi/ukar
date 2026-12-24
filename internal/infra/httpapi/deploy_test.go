package httpapi_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ---------------------------------------------------------------------------
// Fakes — all names prefixed fakeDeploy to avoid collisions with iac teammate.
// ---------------------------------------------------------------------------

type fakeDeployManifestSvc struct {
	manifest  deploy.Manifest
	manifests []deploy.Manifest
	problems  []string
	findings  []string
	err       error
}

func (f *fakeDeployManifestSvc) Save(_ context.Context, _ deploy.Manifest) error { return f.err }
func (f *fakeDeployManifestSvc) ChangeServiceAccount(context.Context, string, deploy.Env, depapp.AccountOp, string, bool) (depapp.AccountResult, error) {
	return depapp.AccountResult{}, f.err
}
func (f *fakeDeployManifestSvc) Retire(context.Context, depapp.RetireRequest) (depapp.RetireResult, error) {
	return depapp.RetireResult{}, f.err
}
func (f *fakeDeployManifestSvc) Get(_ context.Context, _ string, _ deploy.Env) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) List(_ context.Context, _ deploy.Env) ([]deploy.Manifest, error) {
	return f.manifests, f.err
}
func (f *fakeDeployManifestSvc) Validate(_ context.Context, _ string, _ deploy.Env) ([]string, error) {
	return f.problems, f.err
}
func (f *fakeDeployManifestSvc) Audit(_ context.Context, _ string, _ deploy.Env) ([]string, error) {
	return f.findings, f.err
}
func (f *fakeDeployManifestSvc) AddEnvVar(_ context.Context, _ string, _ deploy.Env, _ deploy.EnvVar) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) AddEnvVars(_ context.Context, _ string, _ deploy.Env, _ []deploy.EnvVar) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) SetOwnership(_ context.Context, _ string, _ deploy.Env, _ shared.Ownership) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) SetWriteDelegation(_ context.Context, _ string, _ deploy.Env, _ string, _ bool, _, _ string) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) RemoveEnvVar(_ context.Context, _ string, _ deploy.Env, _ string) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) AddFlag(_ context.Context, _ string, _ deploy.Env, _ deploy.Flag) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) RemoveFlag(_ context.Context, _ string, _ deploy.Env, _ string) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) AddService(_ context.Context, _ string, _ deploy.Env, _ deploy.ServiceSpec) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) AddServiceAccount(_ context.Context, _ string, _ deploy.Env, _ string) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) AddIAM(_ context.Context, _ string, _ deploy.Env, _ deploy.IAMBinding) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) SetNetwork(_ context.Context, _ string, _ deploy.Env, _ deploy.NetworkSpec) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) AddSubscription(_ context.Context, _ string, _ deploy.Env, _ string) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) RemoveSubscription(_ context.Context, _ string, _ deploy.Env, _ string) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) AddParam(_ context.Context, _ string, _ deploy.Env, _ deploy.ParamRef) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) RemoveParam(_ context.Context, _ string, _ deploy.Env, _ string) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) SetWorkload(_ context.Context, _ string, _ deploy.Env, _ deploy.WorkloadSpec) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) SetUseGroups(_ context.Context, _ string, _ deploy.Env, _ bool) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) GroupShow(_ context.Context, _ string, _ deploy.Env, _ string) (deploy.ServiceSpec, error) {
	return deploy.ServiceSpec{}, f.err
}
func (f *fakeDeployManifestSvc) CopyToEnv(_ context.Context, _ string, _, _ deploy.Env) (deploy.Manifest, error) {
	return f.manifest, f.err
}
func (f *fakeDeployManifestSvc) InfraVerify(_ context.Context, _ string, _ deploy.Env) ([]string, []string, error) {
	return f.problems, f.findings, f.err
}

type fakeDeployPipelineSvc struct {
	pipeline deploy.Pipeline
	events   []deploy.PipelineEvent
	err      error
}

func (f *fakeDeployPipelineSvc) Init(_ context.Context, id, svc, ver string, env deploy.Env) (deploy.Pipeline, error) {
	if f.err != nil {
		return deploy.Pipeline{}, f.err
	}
	return deploy.Pipeline{ID: id, Service: svc, Env: env, Status: deploy.PipelineStatusPending}, nil
}
func (f *fakeDeployPipelineSvc) Promote(_ context.Context, _ string) (deploy.Pipeline, error) {
	return f.pipeline, f.err
}
func (f *fakeDeployPipelineSvc) Rollback(_ context.Context, _ string) (deploy.Pipeline, error) {
	return f.pipeline, f.err
}
func (f *fakeDeployPipelineSvc) Retry(_ context.Context, _ string) (deploy.Pipeline, error) {
	return f.pipeline, f.err
}
func (f *fakeDeployPipelineSvc) Status(_ context.Context, _ string) (deploy.Pipeline, error) {
	return f.pipeline, f.err
}
func (f *fakeDeployPipelineSvc) History(_ context.Context, _ string) ([]deploy.PipelineEvent, error) {
	return f.events, f.err
}

type fakeDeployGateSvc struct {
	gate  deploy.Gate
	gates []deploy.Gate
	err   error
}

func (f *fakeDeployGateSvc) Open(_ context.Context, _ string, _ deploy.Stage, _ string) (deploy.Gate, error) {
	return f.gate, f.err
}
func (f *fakeDeployGateSvc) Pass(_ context.Context, _ string, _ deploy.Stage, _, _ string) (deploy.Gate, error) {
	return f.gate, f.err
}
func (f *fakeDeployGateSvc) Fail(_ context.Context, _ string, _ deploy.Stage, _, _ string) (deploy.Gate, error) {
	return f.gate, f.err
}
func (f *fakeDeployGateSvc) Skip(_ context.Context, _ string, _ deploy.Stage, _, _ string) (deploy.Gate, error) {
	return f.gate, f.err
}
func (f *fakeDeployGateSvc) List(_ context.Context, _ string) ([]deploy.Gate, error) {
	return f.gates, f.err
}
func (f *fakeDeployGateSvc) Blocking(_ context.Context, _ string) ([]deploy.Gate, error) {
	return f.gates, f.err
}

type fakeDeployReconcileSvc struct{ err error }

func (f *fakeDeployReconcileSvc) Reconcile(_ context.Context, _ string, _ deploy.Env) (deploy.ReconcileResult, error) {
	return deploy.ReconcileResult{Applied: f.err == nil}, f.err
}

type fakeDeployGenSvc struct{ rendered string }

func (f *fakeDeployGenSvc) RenderManifest(_ deploy.Manifest) string         { return f.rendered }
func (f *fakeDeployGenSvc) RenderPipelineSkeleton(_ deploy.Manifest) string { return f.rendered }

type fakeDeployVizSvc struct{ mermaid string }

func (f *fakeDeployVizSvc) PipelineTopology(_ deploy.Pipeline) string { return f.mermaid }
func (f *fakeDeployVizSvc) GateDashboard(_ []deploy.Gate) string      { return f.mermaid }

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

func newDeployServer(t *testing.T,
	mSvc httpapi.DeployManifestSvc,
	pSvc httpapi.DeployPipelineSvc,
	gSvc httpapi.DeployGateSvc,
	rSvc httpapi.DeployReconcileSvc,
	genSvc httpapi.DeployGenSvc,
	vizSvc httpapi.DeployVizSvc,
) *httptest.Server {
	t.Helper()
	h := httpapi.NewDeployHandlers(httpapi.DeployDeps{
		Manifest: mSvc, Pipeline: pSvc, Gate: gSvc,
		Reconcile: rSvc, Gen: genSvc, Viz: vizSvc,
	})
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

func defaultDeployDeps() (
	*fakeDeployManifestSvc,
	*fakeDeployPipelineSvc,
	*fakeDeployGateSvc,
	*fakeDeployReconcileSvc,
	*fakeDeployGenSvc,
	*fakeDeployVizSvc,
) {
	return &fakeDeployManifestSvc{},
		&fakeDeployPipelineSvc{},
		&fakeDeployGateSvc{},
		&fakeDeployReconcileSvc{},
		&fakeDeployGenSvc{},
		&fakeDeployVizSvc{}
}

func deployPost(t *testing.T, url, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(url, "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	return resp
}

func deployBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	return buf.String()
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestDeployManifestValidate_HappyPath(t *testing.T) {
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	mSvc.problems = []string{} // empty = valid
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp := deployPost(t, srv.URL+"/tools/deploy.manifest-validate",
		`{"service":"auth-svc","env":"dev"}`)
	body := deployBody(t, resp)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "valid") {
		t.Errorf("expected 'valid' in response, got: %s", body)
	}
}

func TestDeployManifestValidate_WithProblems(t *testing.T) {
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	mSvc.problems = []string{"env var[0] missing value"}
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp := deployPost(t, srv.URL+"/tools/deploy.manifest-validate",
		`{"service":"auth-svc","env":"dev"}`)
	body := deployBody(t, resp)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200 even with problems, got %d", resp.StatusCode)
	}
	if !strings.Contains(body, "env var") {
		t.Errorf("expected problems in response, got: %s", body)
	}
}

func TestDeployPipelinePromote_HappyPath(t *testing.T) {
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	pSvc.pipeline = deploy.Pipeline{ID: "pl-001", Status: deploy.PipelineStatusPromoted}
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp := deployPost(t, srv.URL+"/tools/deploy.pipeline-promote", `{"id":"pl-001"}`)
	body := deployBody(t, resp)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "promoted") {
		t.Errorf("expected 'promoted' in response, got: %s", body)
	}
}

func TestDeployPipelinePromote_ErrGateBlocked_Returns422(t *testing.T) {
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	pSvc.err = depapp.ErrGateBlocked
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp := deployPost(t, srv.URL+"/tools/deploy.pipeline-promote", `{"id":"pl-001"}`)
	body := deployBody(t, resp)

	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected 422 for ErrGateBlocked, got %d: %s", resp.StatusCode, body)
	}
}

func TestDeployPipelineStatus_NotFound_Returns404(t *testing.T) {
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	pSvc.err = deploy.ErrNotFound
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp := deployPost(t, srv.URL+"/tools/deploy.pipeline-status", `{"id":"missing"}`)
	body := deployBody(t, resp)

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404 for ErrNotFound, got %d: %s", resp.StatusCode, body)
	}
}

func TestDeployGatePass_HappyPath(t *testing.T) {
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	gSvc.gate = deploy.Gate{Pipeline: "pl-001", Name: "smoke", Status: deploy.GateStatusPassed}
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp := deployPost(t, srv.URL+"/tools/deploy.gate-pass",
		`{"pipeline_id":"pl-001","stage":"deploy","name":"smoke","evidence":"ok"}`)
	body := deployBody(t, resp)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "passed") {
		t.Errorf("expected 'passed' status in response, got: %s", body)
	}
}

func TestDeployReconcile_NilAdapter_Returns422(t *testing.T) {
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	rSvc.err = deploy.ErrReconcilerUnavailable
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp := deployPost(t, srv.URL+"/tools/deploy.reconcile",
		`{"service":"auth-svc","env":"dev"}`)
	body := deployBody(t, resp)

	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected 422 for ErrReconcilerUnavailable, got %d: %s", resp.StatusCode, body)
	}
}

func TestDeployVizPipelineTopology_BodyHasMermaidHeader(t *testing.T) {
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	pSvc.pipeline = deploy.Pipeline{ID: "pl-001", Status: deploy.PipelineStatusPending, Stage: deploy.StagePreflight}
	vizSvc.mermaid = "graph LR\n  preflight[\"preflight\"]\n"
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp := deployPost(t, srv.URL+"/tools/deploy.viz-pipeline-topology", `{"id":"pl-001"}`)
	body := deployBody(t, resp)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "graph LR") {
		t.Errorf("expected Mermaid 'graph LR' header in response, got: %s", body)
	}
	if !strings.Contains(body, "mermaid") {
		t.Errorf("expected 'mermaid' key in JSON response, got: %s", body)
	}
}

func TestDeployVizGateDashboard_BodyHasMermaidHeader(t *testing.T) {
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	gSvc.gates = []deploy.Gate{}
	vizSvc.mermaid = "graph TD\n  empty[\"no gates\"]\n"
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp := deployPost(t, srv.URL+"/tools/deploy.viz-gate-dashboard", `{"pipeline_id":"pl-001"}`)
	body := deployBody(t, resp)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "graph TD") {
		t.Errorf("expected Mermaid 'graph TD' header in viz response, got: %s", body)
	}
}

func TestDeployManifestGet_SecretEnvVarMasked(t *testing.T) {
	const secretVal = "super-secret-password-must-not-appear"
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	m, _ := deploy.NewManifest("auth-svc", deploy.EnvDev, "img:v1",
		nil,
		[]deploy.EnvVar{{Key: "DB_PASS", Value: secretVal, Secret: true}},
		nil, nil, nil, nil,
		deploy.NetworkSpec{}, deploy.WorkloadSpec{}, false)
	mSvc.manifest = m
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp := deployPost(t, srv.URL+"/tools/deploy.manifest-get",
		`{"service":"auth-svc","env":"dev"}`)
	body := deployBody(t, resp)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	if strings.Contains(body, secretVal) {
		t.Errorf("secret value leaked in HTTP response: %s", body)
	}
	if !strings.Contains(body, "***") {
		t.Errorf("expected *** mask for secret env var in response, got: %s", body)
	}
}

func TestDeployMalformedJSON_Returns400(t *testing.T) {
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp := deployPost(t, srv.URL+"/tools/deploy.pipeline-promote", `{bad json`)
	body := deployBody(t, resp)

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("expected 400 for malformed JSON, got %d: %s", resp.StatusCode, body)
	}
}

func TestDeployPipelineInit_HappyPath(t *testing.T) {
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp := deployPost(t, srv.URL+"/tools/deploy.pipeline-init",
		`{"id":"pl-001","service":"auth-svc","version":"v1.0","env":"dev"}`)
	body := deployBody(t, resp)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "pl-001") {
		t.Errorf("expected pipeline ID in response, got: %s", body)
	}
}

func TestDeployErrInvalidTransition_Returns422(t *testing.T) {
	mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc := defaultDeployDeps()
	pSvc.err = deploy.ErrInvalidTransition
	srv := newDeployServer(t, mSvc, pSvc, gSvc, rSvc, genSvc, vizSvc)
	defer srv.Close()

	resp := deployPost(t, srv.URL+"/tools/deploy.pipeline-rollback", `{"id":"pl-001"}`)
	body := deployBody(t, resp)

	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected 422 for ErrInvalidTransition, got %d: %s", resp.StatusCode, body)
	}
}
