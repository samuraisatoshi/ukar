package depapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// Note: fakeManifestRepo and repoKey are defined in manifest_service_test.go.
// fixedClock is defined in manifest_service_test.go.

// ---------------------------------------------------------------------------
// fakeReconciler — in-memory Reconciler implementation.
// ---------------------------------------------------------------------------

type fakeReconciler struct {
	result deploy.ReconcileResult
	err    error
}

// Compile-time conformance assertion.
var _ deploy.Reconciler = (*fakeReconciler)(nil)

func (f *fakeReconciler) Reconcile(_ context.Context, _ deploy.Manifest) (deploy.ReconcileResult, error) {
	return f.result, f.err
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func newReconcileSvc(rec deploy.Reconciler) (*ReconcileService, *fakeManifestRepo) {
	repo := newFakeManifestRepo()
	svc := NewReconcileService(rec, repo, fixedClock{})
	return svc, repo
}

// seedManifest stores a valid manifest in repo keyed by service+env.
func seedManifest(t *testing.T, repo *fakeManifestRepo, service string, env deploy.Env) deploy.Manifest {
	t.Helper()
	m, err := deploy.NewManifest(
		service, env, "gcr.io/proj/svc:v1",
		nil, nil, nil, nil, nil, nil,
		deploy.NetworkSpec{}, deploy.WorkloadSpec{}, false,
	)
	if err != nil {
		t.Fatalf("seedManifest NewManifest: %v", err)
	}
	repo.data[repoKey(m.Service, m.Env)] = m
	return m
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestReconcileService_NilReconcilerFastFail(t *testing.T) {
	svc, repo := newReconcileSvc(nil)
	seedManifest(t, repo, "auth-svc", deploy.EnvDev)

	_, err := svc.Reconcile(context.Background(), "auth-svc", deploy.EnvDev)
	if !errors.Is(err, deploy.ErrReconcilerUnavailable) {
		t.Errorf("expected ErrReconcilerUnavailable, got %v", err)
	}
}

func TestReconcileService_NilReconciler_NoManifestFetchAttempted(t *testing.T) {
	// When Reconciler is nil, we must fail-fast BEFORE loading the manifest.
	// Verify by providing an empty repo — if manifest were fetched first, we'd
	// get ErrNotFound instead of ErrReconcilerUnavailable.
	svc, _ := newReconcileSvc(nil) // empty repo

	_, err := svc.Reconcile(context.Background(), "svc", deploy.EnvDev)
	if !errors.Is(err, deploy.ErrReconcilerUnavailable) {
		t.Errorf("fail-fast must happen before manifest fetch; got %v", err)
	}
}

func TestReconcileService_HappyPath(t *testing.T) {
	want := deploy.ReconcileResult{
		Applied: true,
		Changed: []string{"cloud-run/auth-svc", "pubsub/sub-events"},
		Detail:  "2 resources updated",
	}
	rec := &fakeReconciler{result: want}

	svc, repo := newReconcileSvc(rec)
	seedManifest(t, repo, "auth-svc", deploy.EnvDev)

	got, err := svc.Reconcile(context.Background(), "auth-svc", deploy.EnvDev)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if !got.Applied {
		t.Error("expected Applied=true")
	}
	if got.Detail != want.Detail {
		t.Errorf("Detail mismatch: got %q, want %q", got.Detail, want.Detail)
	}
	if len(got.Changed) != 2 {
		t.Errorf("expected 2 Changed entries, got %d", len(got.Changed))
	}
}

func TestReconcileService_ManifestNotFound(t *testing.T) {
	rec := &fakeReconciler{result: deploy.ReconcileResult{Applied: true}}
	svc, _ := newReconcileSvc(rec) // empty repo

	_, err := svc.Reconcile(context.Background(), "missing-svc", deploy.EnvDev)
	if !errors.Is(err, deploy.ErrNotFound) {
		t.Errorf("expected ErrNotFound for missing manifest, got %v", err)
	}
}

func TestReconcileService_ReconcilerError_Propagated(t *testing.T) {
	sentinel := errors.New("cloud api timeout")
	rec := &fakeReconciler{err: sentinel}

	svc, repo := newReconcileSvc(rec)
	seedManifest(t, repo, "payments-svc", deploy.EnvProd)

	_, err := svc.Reconcile(context.Background(), "payments-svc", deploy.EnvProd)
	if !errors.Is(err, sentinel) {
		t.Errorf("expected reconciler error to propagate, got %v", err)
	}
}
