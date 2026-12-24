package depapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// ReconcileService delegates manifest reconciliation to an injected Reconciler
// adapter. It fails fast when no adapter is wired (nil), returning
// deploy.ErrReconcilerUnavailable — never falls back or silently skips.
//
// Secret values present in a manifest are NEVER logged or surfaced in error
// messages; all reconcile output is produced by the adapter, not this service.
type ReconcileService struct {
	reconciler deploy.Reconciler // may be nil — fail-fast when unset
	manifests  deploy.ManifestRepo
	clock      deploy.Clock
}

// NewReconcileService wires a ReconcileService. reconciler may be nil when the
// cloud adapter is not yet available; every Reconcile call will then fail fast
// with deploy.ErrReconcilerUnavailable.
func NewReconcileService(reconciler deploy.Reconciler, manifests deploy.ManifestRepo, clock deploy.Clock) *ReconcileService {
	return &ReconcileService{
		reconciler: reconciler,
		manifests:  manifests,
		clock:      clock,
	}
}

// Reconcile loads the manifest for service+env and delegates to the Reconciler
// adapter. Returns deploy.ErrReconcilerUnavailable immediately when no adapter
// is wired. Returns deploy.ErrNotFound when the manifest does not exist.
//
// Secret values in the manifest are never emitted in any output or error message.
func (s *ReconcileService) Reconcile(ctx context.Context, service string, env deploy.Env) (deploy.ReconcileResult, error) {
	if s.reconciler == nil {
		return deploy.ReconcileResult{}, deploy.ErrReconcilerUnavailable
	}
	m, err := s.manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.ReconcileResult{}, err
	}
	return s.reconciler.Reconcile(ctx, m)
}
