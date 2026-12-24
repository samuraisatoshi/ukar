package deployhttp

// preflight_cloud_test.go — CD-DEPLOY-PREFLIGHT-CLOUD W2-02: the cloud-real
// checks integrate into deploy.preflight with greenfield semantics —
// will-create never blocks, fail always blocks, missing project/credential is
// an actionable fail, nil factory keeps the data-only behaviour (skip).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// fakeCloudPreflight returns one scripted CloudCheck per method.
type fakeCloudPreflight struct {
	apis, secrets, sa, image, drift, params deploy.CloudCheck
	gotAPIs                                 []string
	gotSecrets                              []string
	gotSA                                   string
	gotImage                                string
	gotProject                              string
	gotParams                               []deploy.ParamRef
}

func (f *fakeCloudPreflight) CheckAPIs(_ context.Context, project string, apis []string) deploy.CloudCheck {
	f.gotProject, f.gotAPIs = project, apis
	return f.apis
}
func (f *fakeCloudPreflight) CheckSecrets(_ context.Context, _ string, names []string) deploy.CloudCheck {
	f.gotSecrets = names
	return f.secrets
}
func (f *fakeCloudPreflight) CheckServiceAccount(_ context.Context, _, email string) deploy.CloudCheck {
	f.gotSA = email
	return f.sa
}
func (f *fakeCloudPreflight) CheckImage(_ context.Context, _, image string) deploy.CloudCheck {
	f.gotImage = image
	return f.image
}
func (f *fakeCloudPreflight) CheckDrift(_ context.Context, _, _ string, _ deploy.Env) deploy.CloudCheck {
	return f.drift
}
func (f *fakeCloudPreflight) CheckParams(_ context.Context, _ string, refs []deploy.ParamRef) deploy.CloudCheck {
	f.gotParams = refs
	return f.params
}

type fakeProjects struct {
	project string
	err     error
}

func (f fakeProjects) ProjectFor(_ context.Context, _ deploy.Env) (string, error) {
	return f.project, f.err
}

func okCheck(name string) deploy.CloudCheck {
	return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckOK}
}

func cloudDeps(m deploy.Manifest, port deploy.CloudPreflight, projects CloudProjectResolver) DeployDeps {
	return DeployDeps{
		Manifest: fakeManifestSvc{manifest: m},
		CloudPreflightFactory: func(_, _ string) (deploy.CloudPreflight, CloudProjectResolver) {
			return port, projects
		},
	}
}

func TestPreflight_Cloud_GreenfieldWillCreatePasses(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"), Image: "img:1"}
	port := &fakeCloudPreflight{
		apis:    deploy.CloudCheck{Name: "cloud-apis", Status: deploy.CloudCheckWillCreate, Detail: "APIs a habilitar: run.googleapis.com"},
		secrets: okCheck("cloud-secrets"),
		sa:      deploy.CloudCheck{Name: "cloud-service-account", Status: deploy.CloudCheckWillCreate, Detail: "SA ausente — fase sa-iam cria"},
		image:   okCheck("cloud-image"),
		drift:   okCheck("cloud-drift"),
	}
	resp := runPreflight(t, cloudDeps(m, port, fakeProjects{project: "acme-api-qa"}))
	if !resp.OK {
		t.Fatalf("greenfield preflight must pass with will-create checks; got %+v", resp.Checks)
	}
	c, ok := findCheck(resp.Checks, "cloud-apis")
	if !ok || c.Status != "will-create" {
		t.Fatalf("cloud-apis = %+v, want will-create", c)
	}
	if port.gotProject != "acme-api-qa" {
		t.Errorf("project passed to port = %q, want acme-api-qa", port.gotProject)
	}
}

func TestPreflight_Cloud_AuthFailBlocksWithInstruction(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"), Image: "img:1"}
	port := &fakeCloudPreflight{
		apis:    deploy.CloudCheck{Name: "cloud-apis", Status: deploy.CloudCheckFail, Detail: "credencial gcloud ausente/expirada — rode: gcloud auth login"},
		secrets: okCheck("cloud-secrets"),
		sa:      okCheck("cloud-service-account"),
		image:   okCheck("cloud-image"),
		drift:   okCheck("cloud-drift"),
	}
	resp := runPreflight(t, cloudDeps(m, port, fakeProjects{project: "acme-api-qa"}))
	if resp.OK {
		t.Fatal("preflight must fail when a cloud check fails")
	}
	c, _ := findCheck(resp.Checks, "cloud-apis")
	if c.Status != "fail" || !strings.Contains(c.Detail, "gcloud auth login") {
		t.Fatalf("cloud-apis = %+v, want fail with remediation command", c)
	}
}

func TestPreflight_Cloud_AllOKPasses(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"), Image: "img:1",
		ServiceAccounts: []string{"sa@p.iam.gserviceaccount.com"},
		EnvVars: []deploy.EnvVar{
			{Key: "DB_PASSWORD", Value: "db-password:latest", Secret: true},
			{Key: "PLAIN", Value: "x"},
		},
		Subscriptions: []string{"jobs-sub"},
	}
	port := &fakeCloudPreflight{
		apis:    okCheck("cloud-apis"),
		secrets: okCheck("cloud-secrets"),
		sa:      okCheck("cloud-service-account"),
		image:   okCheck("cloud-image"),
		drift:   okCheck("cloud-drift"),
	}
	resp := runPreflight(t, cloudDeps(m, port, fakeProjects{project: "acme-api-qa"}))
	if !resp.OK {
		t.Fatalf("all-ok cloud checks must pass; got %+v", resp.Checks)
	}
	// Input derivation: secret NAME extracted from name:version; SA and image
	// forwarded; API set mirrors the runbook's apis phase.
	if len(port.gotSecrets) != 1 || port.gotSecrets[0] != "db-password" {
		t.Errorf("secret names = %v, want [db-password]", port.gotSecrets)
	}
	if port.gotSA != "sa@p.iam.gserviceaccount.com" {
		t.Errorf("sa = %q", port.gotSA)
	}
	if port.gotImage != "img:1" {
		t.Errorf("image = %q", port.gotImage)
	}
	wantAPIs := "artifactregistry.googleapis.com,pubsub.googleapis.com,run.googleapis.com,secretmanager.googleapis.com"
	if got := strings.Join(port.gotAPIs, ","); got != wantAPIs {
		t.Errorf("apis = %s, want %s", got, wantAPIs)
	}
}

func TestPreflight_Cloud_ParamsReachPortAndBlockOnMissing(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"), Image: "img:1",
		Params: []deploy.ParamRef{{Key: "llm_model_name", Reference: "llm-model-name"}},
	}
	port := &fakeCloudPreflight{
		apis: okCheck("cloud-apis"), secrets: okCheck("cloud-secrets"),
		sa: okCheck("cloud-service-account"), image: okCheck("cloud-image"), drift: okCheck("cloud-drift"),
		params: deploy.CloudCheck{Name: "cloud-params", Status: deploy.CloudCheckFail,
			Detail: "params ausentes no Parameter Manager (seed é humano — iac_param-seed): llm-model-name"},
	}
	resp := runPreflight(t, cloudDeps(m, port, fakeProjects{project: "acme-api-qa"}))
	if resp.OK {
		t.Fatal("preflight must fail when cloud-params fails")
	}
	if len(port.gotParams) != 1 || port.gotParams[0].Reference != "llm-model-name" {
		t.Errorf("params forwarded to port = %+v, want [{llm_model_name llm-model-name}]", port.gotParams)
	}
	// requiredAPIs() must mirror apisPhase() (gcloud_renderer.go): a manifest
	// with Params must require parametermanager.googleapis.com so the
	// preflight's "will-create" promise (if it were will-create) is one the
	// runbook's apis phase actually keeps.
	if !strings.Contains(strings.Join(port.gotAPIs, ","), "parametermanager.googleapis.com") {
		t.Errorf("apis = %v, want parametermanager.googleapis.com when manifest has Params", port.gotAPIs)
	}
	c, ok := findCheck(resp.Checks, "cloud-params")
	if !ok || c.Status != "fail" || !strings.Contains(c.Detail, "iac_param-seed") {
		t.Fatalf("cloud-params = %+v, want fail naming iac_param-seed", c)
	}
}

func TestPreflight_Cloud_UnresolvedProjectFails(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"), Image: "img:1"}
	port := &fakeCloudPreflight{}
	resp := runPreflight(t, cloudDeps(m, port, fakeProjects{err: errors.New(`no cloud project registered for env "qa" (workspace.cloud-project-add)`)}))
	if resp.OK {
		t.Fatal("preflight must fail when the env has no registered cloud project")
	}
	c, ok := findCheck(resp.Checks, "cloud-project")
	if !ok || c.Status != "fail" || !strings.Contains(c.Detail, "cloud-project-add") {
		t.Fatalf("cloud-project = %+v, want fail naming workspace.cloud-project-add", c)
	}
}

func TestPreflight_Cloud_SkipsWhenFactoryNil(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa")}
	resp := runPreflight(t, DeployDeps{Manifest: fakeManifestSvc{manifest: m}})
	c, ok := findCheck(resp.Checks, "cloud-preflight")
	if !ok || c.Status != "skip" {
		t.Fatalf("cloud-preflight = %+v, want skip when factory nil", c)
	}
	if !resp.OK {
		t.Errorf("nil factory must not block the data-only preflight; checks=%+v", resp.Checks)
	}
}

// --- W2-03: preflight gate recording -----------------------------------------

type fakePreflightGateRecorder struct {
	pipelineID string
	ok         *bool
	evidence   string
	err        error
}

func (f *fakePreflightGateRecorder) RecordPreflight(_ context.Context, pipelineID string, ok bool, evidence string) (deploy.Gate, error) {
	f.pipelineID, f.ok, f.evidence = pipelineID, &ok, evidence
	if f.err != nil {
		return deploy.Gate{}, f.err
	}
	st := deploy.GateStatusPassed
	if !ok {
		st = deploy.GateStatusFailed
	}
	return deploy.Gate{Pipeline: pipelineID, Stage: deploy.StagePreflight, Name: "preflight", Status: st}, nil
}

// fakeGateSvc embeds DeployGateSvc so only Blocking (what the gate-check
// section calls) needs a real implementation.
type fakeGateSvc struct {
	DeployGateSvc
	blocking []deploy.Gate
}

func (f fakeGateSvc) Blocking(_ context.Context, _ string) ([]deploy.Gate, error) {
	return f.blocking, nil
}

func runPreflightWithPipeline(t *testing.T, deps DeployDeps) preflightResp {
	t.Helper()
	h := NewDeployHandlers(deps)
	body := `{"workspace_id":"ws","service":"api","env":"qa","pipeline_id":"pl-1"}`
	r := httptest.NewRequest("POST", "/tools/deploy.preflight", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.handlePreflight(w, r)
	var resp preflightResp
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return resp
}

func TestPreflight_Gate_RecordsFailWithEvidence(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"), Image: "img:1"}
	port := &fakeCloudPreflight{
		apis:    okCheck("cloud-apis"),
		secrets: okCheck("cloud-secrets"),
		sa:      okCheck("cloud-service-account"),
		image:   deploy.CloudCheck{Name: "cloud-image", Status: deploy.CloudCheckFail, Detail: "imagem não existe no registry"},
		drift:   okCheck("cloud-drift"),
	}
	rec := &fakePreflightGateRecorder{}
	deps := cloudDeps(m, port, fakeProjects{project: "acme-api-qa"})
	deps.Gate = fakeGateSvc{}
	deps.PreflightGate = rec
	resp := runPreflightWithPipeline(t, deps)

	if resp.OK {
		t.Fatal("preflight must fail on cloud-image fail")
	}
	if rec.ok == nil || *rec.ok {
		t.Fatalf("gate must be recorded as failed; got %+v", rec.ok)
	}
	if rec.pipelineID != "pl-1" {
		t.Errorf("pipelineID = %q, want pl-1", rec.pipelineID)
	}
	if !strings.Contains(rec.evidence, "cloud-image") {
		t.Errorf("evidence must name the failing check: %q", rec.evidence)
	}
	if c, ok := findCheck(resp.Checks, "preflight-gate"); !ok || c.Status != "ok" {
		t.Errorf("preflight-gate check = %+v, want ok (recording succeeded)", c)
	}
}

func TestPreflight_Gate_RecordsPassAndRecordErrorBlocks(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"), Image: "img:1"}
	port := &fakeCloudPreflight{
		apis: okCheck("cloud-apis"), secrets: okCheck("cloud-secrets"),
		sa: okCheck("cloud-service-account"), image: okCheck("cloud-image"), drift: okCheck("cloud-drift"),
	}
	rec := &fakePreflightGateRecorder{}
	deps := cloudDeps(m, port, fakeProjects{project: "acme-api-qa"})
	deps.Gate = fakeGateSvc{}
	deps.PreflightGate = rec
	resp := runPreflightWithPipeline(t, deps)
	if !resp.OK || rec.ok == nil || !*rec.ok {
		t.Fatalf("green preflight must record gate passed; resp.OK=%v rec.ok=%v", resp.OK, rec.ok)
	}

	// A recording error must fail the preflight — never a silent non-persist.
	rec2 := &fakePreflightGateRecorder{err: errors.New("pg down")}
	deps.PreflightGate = rec2
	resp = runPreflightWithPipeline(t, deps)
	if resp.OK {
		t.Fatal("preflight must fail when the gate cannot be recorded")
	}
	if c, ok := findCheck(resp.Checks, "preflight-gate"); !ok || c.Status != "fail" {
		t.Errorf("preflight-gate check = %+v, want fail on record error", c)
	}
}

// greenPort returns a fakeCloudPreflight with the 5 checks ok.
func greenPort() *fakeCloudPreflight {
	return &fakeCloudPreflight{
		apis: okCheck("cloud-apis"), secrets: okCheck("cloud-secrets"),
		sa: okCheck("cloud-service-account"), image: okCheck("cloud-image"), drift: okCheck("cloud-drift"),
	}
}

// Review Critical: a failed `preflight` gate from a PREVIOUS run must never
// feed back into this run's recorded outcome — otherwise the gate latches
// failed forever (run 1 fails → gate failed → run 2 green sees itself
// blocking via gate-check → re-records failed).
func TestPreflight_Gate_StaleFailedGateDoesNotLatch(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"), Image: "img:1"}
	rec := &fakePreflightGateRecorder{}
	deps := cloudDeps(m, greenPort(), fakeProjects{project: "acme-api-qa"})
	deps.Gate = fakeGateSvc{blocking: []deploy.Gate{{
		Pipeline: "pl-1", Stage: deploy.StagePreflight, Name: "preflight",
		Status: deploy.GateStatusFailed, Evidence: "run anterior",
	}}}
	deps.PreflightGate = rec
	resp := runPreflightWithPipeline(t, deps)

	if rec.ok == nil || !*rec.ok {
		t.Fatalf("re-run verde deve regravar o gate como PASSED mesmo com o gate failed antigo; rec.ok=%v", rec.ok)
	}
	if c, _ := findCheck(resp.Checks, "gate-check"); c.Status != "ok" {
		t.Errorf("gate-check deve excluir o próprio gate preflight; got %+v", c)
	}
	if !resp.OK {
		t.Errorf("resp.OK deve ser true — o único gate bloqueante era o próprio preflight; checks=%+v", resp.Checks)
	}
}

// Um gate pendente NÃO relacionado bloqueia a resposta (gate-check fail), mas
// o gate `preflight` deve registrar o veredito DOS CHECKS (passed) — o gate
// significa "preflight passou", não "nenhum outro gate bloqueia".
func TestPreflight_Gate_UnrelatedPendingGateDoesNotFailPreflightGate(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"), Image: "img:1"}
	rec := &fakePreflightGateRecorder{}
	deps := cloudDeps(m, greenPort(), fakeProjects{project: "acme-api-qa"})
	deps.Gate = fakeGateSvc{blocking: []deploy.Gate{{
		Pipeline: "pl-1", Stage: deploy.StageDeploy, Name: "smoke-test",
		Status: deploy.GateStatusPending,
	}}}
	deps.PreflightGate = rec
	resp := runPreflightWithPipeline(t, deps)

	if resp.OK {
		t.Fatal("gate pendente não relacionado deve derrubar o OK agregado (gate-check)")
	}
	if c, _ := findCheck(resp.Checks, "gate-check"); c.Status != "fail" {
		t.Errorf("gate-check = %+v, want fail (smoke-test pendente)", c)
	}
	if rec.ok == nil || !*rec.ok {
		t.Fatalf("gate preflight deve ser gravado PASSED (checks verdes); rec.ok=%v", rec.ok)
	}
}
