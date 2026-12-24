package cloud

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

func fakeAbsentLookPath(name string) (string, error) {
	return "", errors.New("executable file not found in $PATH")
}

func fakeFoundLookPath(name string) (string, error) {
	return "/usr/bin/" + name, nil
}

func fakeRun(out []byte, err error) func(context.Context, string, ...string) ([]byte, error) {
	return func(_ context.Context, _ string, _ ...string) ([]byte, error) { return out, err }
}

func newManifest(t *testing.T, service string, envVars []deploy.EnvVar) deploy.Manifest {
	t.Helper()
	m, err := deploy.NewManifest(
		service, deploy.EnvDev, "gcr.io/proj/svc:v1",
		nil, envVars, nil, nil, nil, nil,
		deploy.NetworkSpec{}, deploy.WorkloadSpec{}, false,
	)
	if err != nil {
		t.Fatalf("NewManifest: %v", err)
	}
	return m
}

func TestCloudReconciler_BinaryAbsent_ErrReconcilerUnavailable(t *testing.T) {
	rec := &CloudReconciler{cfg: Config{Binary: "gcloud"}, lookPath: fakeAbsentLookPath}
	rec.run = fakeRun(nil, nil)
	_, err := rec.Reconcile(context.Background(), newManifest(t, "auth-svc", nil))
	if !errors.Is(err, deploy.ErrReconcilerUnavailable) {
		t.Errorf("expected ErrReconcilerUnavailable, got %v", err)
	}
}

func TestCloudReconciler_CredentialAbsent_ErrReconcilerUnavailable(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	t.Setenv("CLOUDSDK_CORE_PROJECT", "")
	t.Setenv("GCLOUD_PROJECT", "")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "")

	rec := &CloudReconciler{cfg: Config{Binary: "gcloud"}, lookPath: fakeFoundLookPath}
	rec.run = fakeRun(nil, nil)
	_, err := rec.Reconcile(context.Background(), newManifest(t, "auth-svc", nil))
	if !errors.Is(err, deploy.ErrReconcilerUnavailable) {
		t.Errorf("expected ErrReconcilerUnavailable, got %v", err)
	}
}

func TestCloudReconciler_GcloudFails_ErrorNotUnavailable(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/fake/creds.json")

	rec := &CloudReconciler{cfg: Config{Binary: "gcloud"}, lookPath: fakeFoundLookPath}
	rec.run = fakeRun([]byte("gcloud: permission denied"), errors.New("exit status 1"))

	_, err := rec.Reconcile(context.Background(), newManifest(t, "auth-svc", nil))
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if errors.Is(err, deploy.ErrReconcilerUnavailable) {
		t.Errorf("gcloud failure should not wrap ErrReconcilerUnavailable")
	}
}

func TestCloudReconciler_GcloudSucceeds_Applied(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/fake/creds.json")

	rec := &CloudReconciler{cfg: Config{Binary: "gcloud"}, lookPath: fakeFoundLookPath}
	rec.run = fakeRun([]byte("Service deployed"), nil)

	result, err := rec.Reconcile(context.Background(), newManifest(t, "auth-svc", nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Applied {
		t.Error("expected Applied=true")
	}
	if len(result.Changed) != 1 || result.Changed[0] != "auth-svc" {
		t.Errorf("unexpected Changed: %v", result.Changed)
	}
}

func TestCloudReconciler_NonCloudRunWorkload_ErrReconcilerUnavailable(t *testing.T) {
	rec := &CloudReconciler{cfg: Config{Binary: "gcloud"}, lookPath: fakeFoundLookPath}
	rec.run = fakeRun(nil, nil)
	m, _ := deploy.NewManifest(
		"svc", deploy.EnvDev, "bin",
		nil, nil, nil, nil, nil, nil,
		deploy.NetworkSpec{}, deploy.WorkloadSpec{}, false,
	)
	// Override WorkloadType to non-cloud-run.
	type workloadTypeSetter interface{ EffectiveWorkloadType() deploy.WorkloadType }
	// We use the WithWorkloadType path via the JSON field directly.
	m2 := m
	m2.WorkloadType = deploy.WorkloadGoBinary

	_, err := rec.Reconcile(context.Background(), m2)
	if !errors.Is(err, deploy.ErrReconcilerUnavailable) {
		t.Errorf("expected ErrReconcilerUnavailable for go-binary workload, got %v", err)
	}
}

func TestCloudReconciler_EmptyImage_ErrReconcilerUnavailable(t *testing.T) {
	rec := &CloudReconciler{cfg: Config{Binary: "gcloud"}, lookPath: fakeFoundLookPath}
	rec.run = fakeRun(nil, nil)
	m, _ := deploy.NewManifest(
		"svc", deploy.EnvDev, "placeholder",
		nil, nil, nil, nil, nil, nil,
		deploy.NetworkSpec{}, deploy.WorkloadSpec{}, false,
	)
	m.Image = ""
	_, err := rec.Reconcile(context.Background(), m)
	if !errors.Is(err, deploy.ErrReconcilerUnavailable) {
		t.Errorf("expected ErrReconcilerUnavailable for empty image, got %v", err)
	}
}

func TestCloudReconciler_SecretEnvVarNotInError(t *testing.T) {
	const secretVal = "super-secret-db-password-xyz-9876"

	rec := &CloudReconciler{cfg: Config{Binary: "gcloud"}, lookPath: fakeAbsentLookPath}
	rec.run = fakeRun(nil, nil)

	m := newManifest(t, "payments-svc", []deploy.EnvVar{
		{Key: "DB_PASSWORD", Value: secretVal, Secret: true},
	})
	m.Env = deploy.EnvProd

	_, err := rec.Reconcile(context.Background(), m)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if strings.Contains(err.Error(), secretVal) {
		t.Errorf("secret value leaked in error: %v", err)
	}
}

func TestCloudReconciler_BuildArgs_SecretNotLiteralInEnvVars(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/fake/creds.json")

	var capturedArgs []string
	rec := &CloudReconciler{cfg: Config{Binary: "gcloud"}, lookPath: fakeFoundLookPath}
	rec.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		capturedArgs = args
		return []byte("ok"), nil
	}

	m := newManifest(t, "svc", []deploy.EnvVar{
		{Key: "PORT", Value: "8080", Secret: false},
		{Key: "API_KEY", Value: "secret-name-in-sm", Secret: true},
	})

	if _, err := rec.Reconcile(context.Background(), m); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	allArgs := strings.Join(capturedArgs, " ")
	if !strings.Contains(allArgs, "--set-env-vars=PORT=8080") {
		t.Errorf("expected --set-env-vars=PORT=8080 in args: %s", allArgs)
	}
	if !strings.Contains(allArgs, "--update-secrets=API_KEY=secret-name-in-sm:latest") {
		t.Errorf("expected --update-secrets in args: %s", allArgs)
	}
	// Literal value "secret-name-in-sm" is a SM resource name — acceptable in --update-secrets.
	// A real plaintext secret must never appear in --set-env-vars.
	if strings.Contains(allArgs, "--set-env-vars=API_KEY") {
		t.Errorf("secret key must not appear in --set-env-vars: %s", allArgs)
	}
}

func TestCloudReconciler_InterfaceConformance(t *testing.T) {
	var _ deploy.Reconciler = NewCloudReconciler(Config{})
}

func TestCloudReconciler_DefaultBinary(t *testing.T) {
	rec := NewCloudReconciler(Config{})
	if rec.cfg.Binary != "gcloud" {
		t.Errorf("expected default binary 'gcloud', got %q", rec.cfg.Binary)
	}
}
