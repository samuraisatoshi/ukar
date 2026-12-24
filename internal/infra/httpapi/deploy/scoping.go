package deployhttp

// scoping.go — per-request workspace/governance scoping helpers for the deploy
// handlers, split out of deploy.go (LOC hotspot). Two scoping modes coexist:
// governance scope (component→orchestrator: manifest, reverseEngineer) and raw
// request workspace (iacConfig — iac_config-manage writes to the raw scope).

import (
	"context"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// manifest returns the manifest service scoped to this request's governance
// workspace (EP-117 W0). When ManifestFactory is nil it falls back to the
// boot-scoped Manifest (used by unit tests). Otherwise it reads X-Ukar-Workspace
// (falling back to BootWorkspaceID), resolves the governance scope
// (component→orchestrator), and builds a per-request scoped service.
func (h *DeployHandlers) manifest(r *http.Request) DeployManifestSvc {
	if h.d.ManifestFactory == nil {
		return h.d.Manifest
	}
	requestor, scope := h.requestorAndScope(r)
	// Wrap the scoped service with EP-117 ownership authority (hard-block writes
	// to non-owners; filter reads to owner/consumer/orchestrator).
	return newAuthzManifestSvc(h.d.ManifestFactory(scope), requestor, scope, h.d.Notifier)
}

// rawManifest returns the manifest service scoped like manifest(r), but WITHOUT
// the EP-117 authz decorator (no CanRead/CanWrite gating). Post-review fix
// (NOVO-5, 2026-08-29): deploy.manifest-set-write-delegation's platform-owned
// pre-check must read the manifest to inspect PlatformOwned, but that read must
// not itself impose the ownership gate — this endpoint is deliberately NOT
// ownership-gated (see authzManifestSvc.SetWriteDelegation), since its entire
// purpose is letting a human grant write access to a workspace that is neither
// owner nor consumer. Reading through the decorated manifest(r) here would 403
// exactly the requestor the feature exists to unblock.
func (h *DeployHandlers) rawManifest(r *http.Request) DeployManifestSvc {
	if h.d.ManifestFactory == nil {
		return h.d.Manifest
	}
	_, scope := h.requestorAndScope(r)
	return h.d.ManifestFactory(scope)
}

// iacConfig returns the IaC governance checker scoped to the request's workspace
// (X-Ukar-Workspace, falling back to boot) — where iac_config-manage wrote the
// entry. Falls back to the boot-bound IaCConfig (tests). nil = gate disabled.
func (h *DeployHandlers) iacConfig(r *http.Request) IaCConfigChecker {
	if h.d.IaCConfigFactory != nil {
		ws := r.Header.Get("X-Ukar-Workspace")
		if ws == "" {
			ws = h.d.BootWorkspaceID
		}
		return h.d.IaCConfigFactory(ws)
	}
	return h.d.IaCConfig
}

// reverseEngineer returns the reverse-engineer service scoped to the request's
// governance workspace (component→orchestrator, same scoping as manifest(r)) —
// so scans audit the manifests the caller actually governs. The requestor is
// forwarded so the wiring applies the EP-117 read filter (CanRead): a component
// must not receive sibling services' env-key inventory. Falls back to the
// boot-scoped ReverseEngineer (tests). nil = reader not configured.
func (h *DeployHandlers) reverseEngineer(r *http.Request) DeployReverseEngineerSvc {
	if h.d.ReverseEngineerFactory != nil {
		requestor, scope := h.requestorAndScope(r)
		return h.d.ReverseEngineerFactory(requestor, scope)
	}
	return h.d.ReverseEngineer
}

// runbookCompile returns the per-request deploy.runbook-compile service, scoped
// to the governance workspace like reverseEngineer(r). nil = not configured.
func (h *DeployHandlers) runbookCompile(r *http.Request) DeployRunbookCompileSvc {
	if h.d.RunbookCompileFactory == nil {
		return nil
	}
	requestor, scope := h.requestorAndScope(r)
	return h.d.RunbookCompileFactory(requestor, scope)
}

// requestorAndScope returns the calling workspace (X-Ukar-Workspace, falling back
// to the boot workspace) and its governance scope (component→orchestrator).
func (h *DeployHandlers) requestorAndScope(r *http.Request) (requestor, scope string) {
	requestor = r.Header.Get("X-Ukar-Workspace")
	if requestor == "" {
		requestor = h.d.BootWorkspaceID
	}
	scope = requestor
	if h.d.Workspaces != nil {
		scope = h.d.Workspaces.GovernanceScope(r.Context(), requestor)
	}
	return requestor, scope
}

// authzManifestReadRepo decorates a deploy.ManifestRepo with the EP-117 read
// filter: reads only return manifests the requestor can see (owner, consumer,
// or the governance scope itself — Manifest.CanRead). Used by read-only
// consumers built per request (reverse-engineer); writes are NOT authorised
// here and must not be routed through this decorator.
type authzManifestReadRepo struct {
	inner     deploy.ManifestRepo
	requestor string
	scope     string
}

// NewAuthzManifestReadRepo wraps repo so reads are filtered by CanRead for the
// given requestor within the governance scope. Exposed for the composition root.
func NewAuthzManifestReadRepo(repo deploy.ManifestRepo, requestor, scope string) deploy.ManifestRepo {
	return &authzManifestReadRepo{inner: repo, requestor: requestor, scope: scope}
}

func (a *authzManifestReadRepo) GetManifest(ctx context.Context, service string, env deploy.Env) (deploy.Manifest, error) {
	m, err := a.inner.GetManifest(ctx, service, env)
	if err != nil {
		return m, err
	}
	if !m.CanRead(a.requestor, a.scope) {
		return deploy.Manifest{}, deploy.ErrNotFound
	}
	return m, nil
}

func (a *authzManifestReadRepo) ListManifests(ctx context.Context, env deploy.Env) ([]deploy.Manifest, error) {
	all, err := a.inner.ListManifests(ctx, env)
	if err != nil {
		return nil, err
	}
	out := make([]deploy.Manifest, 0, len(all))
	for _, m := range all {
		if m.CanRead(a.requestor, a.scope) {
			out = append(out, m)
		}
	}
	return out, nil
}

func (a *authzManifestReadRepo) SaveManifest(ctx context.Context, m deploy.Manifest) error {
	return deploy.ErrReadOnlyRepo
}

func (a *authzManifestReadRepo) DeleteManifest(ctx context.Context, service string, env deploy.Env) error {
	return deploy.ErrReadOnlyRepo
}
