package depapp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// ---------------------------------------------------------------------------
// fixedClock — deterministic Clock for all depapp tests.
// ---------------------------------------------------------------------------

type fixedClock struct{}

func (fixedClock) Now() time.Time { return time.Unix(1700000000, 0).UTC() }

// ---------------------------------------------------------------------------
// fakeManifestRepo — in-memory ManifestRepo implementation.
// ---------------------------------------------------------------------------

type fakeManifestRepo struct {
	data map[string]deploy.Manifest
}

// Compile-time conformance assertion — fails to build if interface drifts.
var _ deploy.ManifestRepo = (*fakeManifestRepo)(nil)

func newFakeManifestRepo() *fakeManifestRepo {
	return &fakeManifestRepo{data: map[string]deploy.Manifest{}}
}

func repoKey(service string, env deploy.Env) string {
	return service + "|" + string(env)
}

func (f *fakeManifestRepo) GetManifest(_ context.Context, service string, env deploy.Env) (deploy.Manifest, error) {
	m, ok := f.data[repoKey(service, env)]
	if !ok {
		return deploy.Manifest{}, deploy.ErrNotFound
	}
	return m, nil
}

func (f *fakeManifestRepo) SaveManifest(_ context.Context, m deploy.Manifest) error {
	f.data[repoKey(m.Service, m.Env)] = m
	return nil
}

func (f *fakeManifestRepo) DeleteManifest(_ context.Context, service string, env deploy.Env) error {
	delete(f.data, repoKey(service, env))
	return nil
}

func (f *fakeManifestRepo) ListManifests(_ context.Context, env deploy.Env) ([]deploy.Manifest, error) {
	out := make([]deploy.Manifest, 0, len(f.data))
	for _, m := range f.data {
		if env == "" || m.Env == env {
			out = append(out, m)
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func newManifestSvc() (*ManifestService, *fakeManifestRepo) {
	repo := newFakeManifestRepo()
	svc := NewManifestService(ManifestPorts{Manifests: repo}, fixedClock{})
	return svc, repo
}

// validManifest returns a minimal structurally-valid manifest for dev.
func validManifest() deploy.Manifest {
	m, err := deploy.NewManifest(
		"auth-svc", deploy.EnvDev, "gcr.io/proj/auth:v1",
		nil, nil, nil, nil, nil, nil,
		deploy.NetworkSpec{}, deploy.WorkloadSpec{}, false,
	)
	if err != nil {
		panic("validManifest: " + err.Error())
	}
	return m
}

// ---------------------------------------------------------------------------
// Save tests
// ---------------------------------------------------------------------------

func TestManifestServiceSave_ValidPersists(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()
	m := validManifest()

	if err := svc.Save(ctx, m); err != nil {
		t.Fatalf("Save valid manifest: %v", err)
	}
	if _, ok := repo.data[repoKey(m.Service, m.Env)]; !ok {
		t.Error("manifest not persisted after Save")
	}
}

func TestManifestServiceSave_InvalidReturnsErrManifestInvalid(t *testing.T) {
	svc, _ := newManifestSvc()
	ctx := context.Background()

	// Construct manifest directly with a structurally invalid env var
	// (non-secret with empty value — detected by Manifest.Validate).
	m := validManifest()
	m.EnvVars = append(m.EnvVars, deploy.EnvVar{Key: "BAD", Value: "", Secret: false})

	err := svc.Save(ctx, m)
	if err == nil {
		t.Fatal("expected error for invalid manifest, got nil")
	}
	if !errors.Is(err, ErrManifestInvalid) {
		t.Errorf("expected ErrManifestInvalid (errors.Is), got %T: %v", err, err)
	}
}

// ---------------------------------------------------------------------------
// Get / List tests
// ---------------------------------------------------------------------------

func TestManifestServiceGet_NotFound(t *testing.T) {
	svc, _ := newManifestSvc()
	_, err := svc.Get(context.Background(), "missing-svc", deploy.EnvDev)
	if !errors.Is(err, deploy.ErrNotFound) {
		t.Errorf("expected deploy.ErrNotFound, got %v", err)
	}
}

func TestManifestServiceList_ReturnsAll(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()
	m1 := validManifest()
	m2, _ := deploy.NewManifest("other-svc", deploy.EnvDev, "img:1",
		nil, nil, nil, nil, nil, nil,
		deploy.NetworkSpec{}, deploy.WorkloadSpec{}, false)

	_ = repo.SaveManifest(ctx, m1)
	_ = repo.SaveManifest(ctx, m2)

	got, err := svc.List(ctx, deploy.EnvDev)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("expected 2 manifests, got %d", len(got))
	}
}

// ---------------------------------------------------------------------------
// Validate tests
// ---------------------------------------------------------------------------

func TestManifestServiceValidate_ReturnsProblems(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()

	// Inject invalid manifest directly (bypasses Save validation).
	m := validManifest()
	m.EnvVars = append(m.EnvVars, deploy.EnvVar{Key: "BAD", Value: "", Secret: false})
	repo.data[repoKey(m.Service, m.Env)] = m

	problems, err := svc.Validate(ctx, m.Service, m.Env)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(problems) == 0 {
		t.Error("expected at least one validation problem for empty non-secret env var")
	}
}

func TestManifestServiceValidate_ValidManifestEmpty(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()
	m := validManifest()
	repo.data[repoKey(m.Service, m.Env)] = m

	problems, err := svc.Validate(ctx, m.Service, m.Env)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(problems) != 0 {
		t.Errorf("expected no problems for valid manifest, got: %v", problems)
	}
}

// ---------------------------------------------------------------------------
// Audit tests
// ---------------------------------------------------------------------------

func TestManifestServiceAudit_SecretDetectedAndMasked(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()

	const rawSecret = "super-secret-api-key-do-not-leak-9876"

	// Build manifest with secret env var that has a plaintext value stored.
	m, _ := deploy.NewManifest(
		"auth-svc", deploy.EnvDev, "gcr.io/proj/auth:v1",
		nil,
		[]deploy.EnvVar{{Key: "API_KEY", Value: rawSecret, Secret: true}},
		nil, nil, nil, nil,
		deploy.NetworkSpec{}, deploy.WorkloadSpec{}, false,
	)
	repo.data[repoKey(m.Service, m.Env)] = m

	findings, err := svc.Audit(ctx, m.Service, m.Env)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	if len(findings) == 0 {
		t.Fatal("expected at least one finding for plaintext secret env var")
	}

	// CRITICAL: the raw secret must NOT appear in any finding.
	for _, f := range findings {
		if strings.Contains(f, rawSecret) {
			t.Errorf("finding leaks raw secret value; finding=%q", f)
		}
	}

	// The finding must reference the env var key so it is actionable.
	mentionsKey := false
	for _, f := range findings {
		if strings.Contains(f, "API_KEY") {
			mentionsKey = true
		}
	}
	if !mentionsKey {
		t.Error("expected at least one finding to reference env var key API_KEY")
	}

	// The finding must contain the mask marker.
	hasMask := false
	for _, f := range findings {
		if strings.Contains(f, "***") {
			hasMask = true
		}
	}
	if !hasMask {
		t.Error("expected *** mask marker in audit finding")
	}
}

func TestManifestServiceAudit_BroadIAM(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()

	m, _ := deploy.NewManifest(
		"auth-svc", deploy.EnvDev, "gcr.io/proj/auth:v1",
		nil, nil, nil,
		[]deploy.IAMBinding{{Member: "user:alice@example.com", Role: "roles/owner"}},
		nil, nil,
		deploy.NetworkSpec{}, deploy.WorkloadSpec{}, false,
	)
	repo.data[repoKey(m.Service, m.Env)] = m

	findings, err := svc.Audit(ctx, m.Service, m.Env)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	found := false
	for _, f := range findings {
		if strings.Contains(f, "roles/owner") {
			found = true
		}
	}
	if !found {
		t.Error("expected finding for overly broad IAM role roles/owner")
	}
}

func TestManifestServiceAudit_ProdNoVPC(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()

	m, _ := deploy.NewManifest(
		"auth-svc", deploy.EnvProd, "gcr.io/proj/auth:v1",
		nil, nil, nil, nil, nil, nil,
		deploy.NetworkSpec{VPC: ""}, deploy.WorkloadSpec{}, false,
	)
	repo.data[repoKey(m.Service, m.Env)] = m

	findings, err := svc.Audit(ctx, m.Service, m.Env)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	found := false
	for _, f := range findings {
		if strings.Contains(strings.ToLower(f), "vpc") {
			found = true
		}
	}
	if !found {
		t.Error("expected prod-no-VPC finding")
	}
}

func TestManifestServiceAudit_NoFindingsClean(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()

	m, _ := deploy.NewManifest(
		"auth-svc", deploy.EnvProd, "gcr.io/proj/auth:v1",
		nil, nil, nil,
		[]deploy.IAMBinding{{Member: "serviceAccount:sa@p.iam.gserviceaccount.com", Role: "roles/run.invoker"}},
		nil, nil,
		deploy.NetworkSpec{VPC: "my-vpc"}, deploy.WorkloadSpec{}, false,
	)
	repo.data[repoKey(m.Service, m.Env)] = m

	findings, err := svc.Audit(ctx, m.Service, m.Env)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("expected no findings for clean manifest, got: %v", findings)
	}
}

// ---------------------------------------------------------------------------
// Mutation tests
// ---------------------------------------------------------------------------

func TestManifestServiceAddEnvVar_PersistsAndReturnsUpdated(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()
	m := validManifest()
	_ = repo.SaveManifest(ctx, m)

	ev := deploy.EnvVar{Key: "PORT", Value: "8080", Secret: false}
	got, err := svc.AddEnvVar(ctx, m.Service, m.Env, ev)
	if err != nil {
		t.Fatalf("AddEnvVar: %v", err)
	}

	// Returned manifest must contain the new env var.
	found := false
	for _, e := range got.EnvVars {
		if e.Key == "PORT" {
			found = true
		}
	}
	if !found {
		t.Error("returned manifest missing PORT env var")
	}

	// Repo must be updated.
	stored, _ := repo.GetManifest(ctx, m.Service, m.Env)
	found = false
	for _, e := range stored.EnvVars {
		if e.Key == "PORT" {
			found = true
		}
	}
	if !found {
		t.Error("AddEnvVar: repo not updated")
	}
}

func TestManifestServiceRemoveEnvVar(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()

	m, _ := deploy.NewManifest(
		"auth-svc", deploy.EnvDev, "gcr.io/proj/auth:v1",
		nil,
		[]deploy.EnvVar{{Key: "PORT", Value: "8080", Secret: false}},
		nil, nil, nil, nil,
		deploy.NetworkSpec{}, deploy.WorkloadSpec{}, false,
	)
	repo.data[repoKey(m.Service, m.Env)] = m

	got, err := svc.RemoveEnvVar(ctx, m.Service, m.Env, "PORT")
	if err != nil {
		t.Fatalf("RemoveEnvVar: %v", err)
	}
	for _, ev := range got.EnvVars {
		if ev.Key == "PORT" {
			t.Error("PORT env var should have been removed from returned manifest")
		}
	}
}

func TestManifestServiceRemoveSubscription(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()

	m, _ := deploy.NewManifest(
		"pipeline-finalizer-go", deploy.EnvDev, "gcr.io/proj/pipeline-finalizer-go:v1",
		nil, nil, nil, nil, nil,
		[]string{"items-classified-push"},
		deploy.NetworkSpec{}, deploy.WorkloadSpec{}, false,
	)
	repo.data[repoKey(m.Service, m.Env)] = m

	got, err := svc.RemoveSubscription(ctx, m.Service, m.Env, "items-classified-push")
	if err != nil {
		t.Fatalf("RemoveSubscription: %v", err)
	}
	for _, sub := range got.Subscriptions {
		if sub == "items-classified-push" {
			t.Error("items-classified-push should have been removed from returned manifest")
		}
	}
}

func TestManifestServiceRemoveSubscription_AbsentIsNoop(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()
	m := validManifest()
	repo.data[repoKey(m.Service, m.Env)] = m

	got, err := svc.RemoveSubscription(ctx, m.Service, m.Env, "does-not-exist")
	if err != nil {
		t.Fatalf("RemoveSubscription on absent subscription should not error: %v", err)
	}
	if len(got.Subscriptions) != len(m.Subscriptions) {
		t.Errorf("expected subscription count unchanged, got %d want %d", len(got.Subscriptions), len(m.Subscriptions))
	}
}

func TestManifestServiceAddFlag(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()
	m := validManifest()
	repo.data[repoKey(m.Service, m.Env)] = m

	got, err := svc.AddFlag(ctx, m.Service, m.Env, deploy.Flag{Name: "dark-mode", Enabled: true})
	if err != nil {
		t.Fatalf("AddFlag: %v", err)
	}
	if len(got.Flags) == 0 {
		t.Error("expected flags in returned manifest after AddFlag")
	}
}

func TestManifestServiceSetNetwork(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()
	m := validManifest()
	repo.data[repoKey(m.Service, m.Env)] = m

	net := deploy.NetworkSpec{VPC: "my-vpc", Subnet: "my-subnet", IngressInternal: true}
	got, err := svc.SetNetwork(ctx, m.Service, m.Env, net)
	if err != nil {
		t.Fatalf("SetNetwork: %v", err)
	}
	if got.Network.VPC != "my-vpc" {
		t.Errorf("SetNetwork: expected VPC=my-vpc, got %q", got.Network.VPC)
	}
}

func TestManifestServiceSetUseGroups(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()
	m := validManifest()
	repo.data[repoKey(m.Service, m.Env)] = m

	got, err := svc.SetUseGroups(ctx, m.Service, m.Env, true)
	if err != nil {
		t.Fatalf("SetUseGroups: %v", err)
	}
	if !got.UseGroups {
		t.Error("SetUseGroups: expected UseGroups=true")
	}
}

// TestManifestServiceMutation_PreservesFieldsRebuildDoesNotCarry regression-tests
// rebuild() (manifest_service.go): NewManifest's signature intentionally does
// NOT take WorkloadType/Ownership/Params (backward compat), so rebuild() must
// explicitly re-attach all three after reconstructing the manifest — any ONE
// mutation (AddFlag here, arbitrarily) must never silently drop them. Without
// this test, deleting any of the three preserve lines keeps the suite green.
func TestManifestServiceMutation_PreservesFieldsRebuildDoesNotCarry(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()
	m := validManifest()
	m.WorkloadType = deploy.WorkloadGoBinary
	m.OwnerWorkspaceID = "COMP-A"
	m.Params = []deploy.ParamRef{{Key: "llm_model_name", Reference: "llm-model-name"}}
	repo.data[repoKey(m.Service, m.Env)] = m

	got, err := svc.AddFlag(ctx, m.Service, m.Env, deploy.Flag{Name: "dark-mode", Enabled: true})
	if err != nil {
		t.Fatalf("AddFlag: %v", err)
	}
	if got.WorkloadType != deploy.WorkloadGoBinary {
		t.Errorf("AddFlag must preserve WorkloadType, got %q", got.WorkloadType)
	}
	if got.OwnerWorkspaceID != "COMP-A" {
		t.Errorf("AddFlag must preserve Ownership, got %q", got.OwnerWorkspaceID)
	}
	if len(got.Params) != 1 || got.Params[0].Key != "llm_model_name" {
		t.Fatalf("AddFlag must preserve Params, got %+v", got.Params)
	}
}

func TestManifestServiceSetWorkload_InvalidRejectsErrManifestInvalid(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()
	m := validManifest()
	repo.data[repoKey(m.Service, m.Env)] = m

	// MaxInstances < MinInstances — structurally invalid.
	bad := deploy.WorkloadSpec{CPU: "1", Memory: "512Mi", MinInstances: 5, MaxInstances: 2}
	_, err := svc.SetWorkload(ctx, m.Service, m.Env, bad)
	if !errors.Is(err, ErrManifestInvalid) {
		t.Errorf("expected ErrManifestInvalid for invalid workload, got %v", err)
	}
}
