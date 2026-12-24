package deployhttp

import (
	"context"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// errForbidden marks an EP-117 ownership authority denial. deployErr maps it to
// HTTP 403.
var errForbidden = errors.New("forbidden")

// forbid wraps errForbidden with a human-readable reason.
func forbid(format string, args ...any) error {
	return fmt.Errorf("%s: %w", fmt.Sprintf(format, args...), errForbidden)
}

// authzManifestSvc decorates a governance-scoped DeployManifestSvc with EP-117
// ownership authority (hard-block):
//   - write: only a config's owner may mutate it; a platform-owned config may only
//     be written by the orchestrator; a new/legacy-unowned config is adopted by the
//     requestor (owner auto-tagged) on save.
//   - read: only the owner, a listed consumer, or the orchestrator that stores the
//     config may read it; list results are filtered to readable manifests.
//
// requestor is the calling workspace (X-Ukar-Workspace); scope is its governance
// (orchestrator) workspace, where the config is stored.
type authzManifestSvc struct {
	DeployManifestSvc
	requestor string
	scope     string
	notifier  ConsumerNotifier
}

func newAuthzManifestSvc(inner DeployManifestSvc, requestor, scope string, notifier ConsumerNotifier) *authzManifestSvc {
	return &authzManifestSvc{DeployManifestSvc: inner, requestor: requestor, scope: scope, notifier: notifier}
}

// ---------------------------------------------------------------------------
// Ownership resolution / checks
// ---------------------------------------------------------------------------

// resolveWriteOwnership authorizes a full save and returns the ownership to
// persist. An existing owned manifest keeps its ownership (only its owner may
// write); a new or legacy-unowned manifest establishes ownership.
func (a *authzManifestSvc) resolveWriteOwnership(ctx context.Context, service string, env deploy.Env, incoming shared.Ownership) (shared.Ownership, error) {
	existing, err := a.DeployManifestSvc.Get(ctx, service, env)
	if err == nil && existing.OwnerWorkspaceID != "" {
		if cerr := a.checkWrite(existing.Ownership); cerr != nil {
			return shared.Ownership{}, cerr
		}
		return existing.Ownership, nil // ownership immutable here; changed via W3 facilitators
	}
	return a.establishOwner(incoming)
}

// establishOwner determines the owner for a new (or adopted legacy) config.
func (a *authzManifestSvc) establishOwner(incoming shared.Ownership) (shared.Ownership, error) {
	own := incoming
	// SECURITY (post-review fix, 2026-08-29): DelegatedWriters/DelegationAudit
	// must NEVER come from the deploy.manifest-save wire body. Both are set
	// ONLY by SetWriteDelegation (human-gated) — DelegatedWriters is the write
	// grant itself, DelegationAudit is its audit trail. Stripping only the
	// former (an earlier fix) left the latter forgeable: an agent could plant a
	// fake grantor/justification, or a fake RevokedAt to hide a real grant,
	// even though DelegatedWriters itself no longer took effect.
	own.DelegatedWriters = nil
	own.DelegationAudit = nil
	switch {
	case own.PlatformOwned:
		if a.requestor != a.scope {
			return shared.Ownership{}, forbid("platform-owned config can only be created by the orchestrator %q", a.scope)
		}
		own.OwnerWorkspaceID = a.scope
	case own.OwnerWorkspaceID == "":
		own.OwnerWorkspaceID = a.requestor // transparent auto-tag
	case own.OwnerWorkspaceID != a.requestor:
		return shared.Ownership{}, forbid("cannot create config owned by another workspace %q", own.OwnerWorkspaceID)
	}
	if err := own.Validate(a.scope); err != nil {
		return shared.Ownership{}, err
	}
	return own, nil
}

// checkWrite enforces that the requestor may mutate an owned config.
func (a *authzManifestSvc) checkWrite(own shared.Ownership) error {
	if own.PlatformOwned {
		if a.requestor != a.scope {
			return forbid("platform-owned config: only the orchestrator %q may write", a.scope)
		}
		return nil
	}
	if !own.CanWrite(a.requestor) {
		return forbid("only the owner %q may write this config", own.OwnerWorkspaceID)
	}
	return nil
}

// authorizeMutation loads an existing manifest and checks write authority. A
// missing or legacy-unowned manifest is allowed (adopted on the next full save).
func (a *authzManifestSvc) authorizeMutation(ctx context.Context, service string, env deploy.Env) error {
	existing, err := a.DeployManifestSvc.Get(ctx, service, env)
	if err != nil || existing.OwnerWorkspaceID == "" {
		return nil
	}
	return a.checkWrite(existing.Ownership)
}

// ---------------------------------------------------------------------------
// Reads — enforce/ filter by ownership
// ---------------------------------------------------------------------------

func (a *authzManifestSvc) Get(ctx context.Context, service string, env deploy.Env) (deploy.Manifest, error) {
	m, err := a.DeployManifestSvc.Get(ctx, service, env)
	if err != nil {
		return m, err
	}
	if !m.CanRead(a.requestor, a.scope) {
		return deploy.Manifest{}, forbid("workspace %q is not an owner or consumer of %s/%s", a.requestor, service, string(env))
	}
	return m, nil
}

func (a *authzManifestSvc) List(ctx context.Context, env deploy.Env) ([]deploy.Manifest, error) {
	all, err := a.DeployManifestSvc.List(ctx, env)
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

// ---------------------------------------------------------------------------
// Writes — authorize then delegate. Mutations preserve the persisted ownership
// (the underlying service loads the full manifest, mutates one field, and saves).
// ---------------------------------------------------------------------------

func (a *authzManifestSvc) Save(ctx context.Context, m deploy.Manifest) error {
	own, err := a.resolveWriteOwnership(ctx, m.Service, m.Env, m.Ownership)
	if err != nil {
		return err
	}
	m.Ownership = own
	return a.DeployManifestSvc.Save(ctx, m)
}

func (a *authzManifestSvc) AddEnvVar(ctx context.Context, service string, env deploy.Env, ev deploy.EnvVar) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.AddEnvVar(ctx, service, env, ev)
}

func (a *authzManifestSvc) AddEnvVars(ctx context.Context, service string, env deploy.Env, evs []deploy.EnvVar) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.AddEnvVars(ctx, service, env, evs)
}

func (a *authzManifestSvc) RemoveEnvVar(ctx context.Context, service string, env deploy.Env, key string) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.RemoveEnvVar(ctx, service, env, key)
}

func (a *authzManifestSvc) AddFlag(ctx context.Context, service string, env deploy.Env, f deploy.Flag) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.AddFlag(ctx, service, env, f)
}

func (a *authzManifestSvc) RemoveFlag(ctx context.Context, service string, env deploy.Env, name string) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.RemoveFlag(ctx, service, env, name)
}

func (a *authzManifestSvc) AddService(ctx context.Context, service string, env deploy.Env, svc deploy.ServiceSpec) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.AddService(ctx, service, env, svc)
}

func (a *authzManifestSvc) AddServiceAccount(ctx context.Context, service string, env deploy.Env, sa string) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.AddServiceAccount(ctx, service, env, sa)
}

func (a *authzManifestSvc) AddIAM(ctx context.Context, service string, env deploy.Env, b deploy.IAMBinding) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.AddIAM(ctx, service, env, b)
}

func (a *authzManifestSvc) SetNetwork(ctx context.Context, service string, env deploy.Env, net deploy.NetworkSpec) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.SetNetwork(ctx, service, env, net)
}

func (a *authzManifestSvc) AddSubscription(ctx context.Context, service string, env deploy.Env, sub string) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.AddSubscription(ctx, service, env, sub)
}

func (a *authzManifestSvc) RemoveSubscription(ctx context.Context, service string, env deploy.Env, sub string) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.RemoveSubscription(ctx, service, env, sub)
}

func (a *authzManifestSvc) AddParam(ctx context.Context, service string, env deploy.Env, p deploy.ParamRef) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.AddParam(ctx, service, env, p)
}

func (a *authzManifestSvc) RemoveParam(ctx context.Context, service string, env deploy.Env, key string) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.RemoveParam(ctx, service, env, key)
}

func (a *authzManifestSvc) SetWorkload(ctx context.Context, service string, env deploy.Env, w deploy.WorkloadSpec) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.SetWorkload(ctx, service, env, w)
}

func (a *authzManifestSvc) SetUseGroups(ctx context.Context, service string, env deploy.Env, useGroups bool) (deploy.Manifest, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.SetUseGroups(ctx, service, env, useGroups)
}

// SetOwnership changes the ownership markers. Only the current owner may do so
// (the orchestrator for platform-owned; a legacy-unowned manifest is adoptable).
// The resulting ownership must remain valid for the storing orchestrator.
func (a *authzManifestSvc) SetOwnership(ctx context.Context, service string, env deploy.Env, own shared.Ownership) (deploy.Manifest, error) {
	existing, err := a.DeployManifestSvc.Get(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	if existing.OwnerWorkspaceID != "" {
		if cerr := a.checkWrite(existing.Ownership); cerr != nil {
			return deploy.Manifest{}, cerr
		}
	}
	if verr := own.Validate(a.scope); verr != nil {
		return deploy.Manifest{}, verr
	}
	res, err := a.DeployManifestSvc.SetOwnership(ctx, service, env, own)
	if err != nil {
		return deploy.Manifest{}, err
	}
	// Best-effort: notify consumers that the shared config changed (EP-117 W4).
	if a.notifier != nil && len(own.Consumers) > 0 {
		a.notifier.NotifyConsumers(ctx, own.Consumers, service, string(env), "ownership/consumers changed")
	}
	return res, nil
}

func (a *authzManifestSvc) CopyToEnv(ctx context.Context, service string, sourceEnv, targetEnv deploy.Env) (deploy.Manifest, error) {
	// The copy is authored by the owner of the source manifest.
	if err := a.authorizeMutation(ctx, service, sourceEnv); err != nil {
		return deploy.Manifest{}, err
	}
	return a.DeployManifestSvc.CopyToEnv(ctx, service, sourceEnv, targetEnv)
}

// SetWriteDelegation is the ONE deliberate exception in this file: it does NOT
// call checkWrite/authorizeMutation. Delegation (Decision D, 2026-08-29) is
// authorized by explicit human approval alone (by_human=true, checked in
// handleManifestSetWriteDelegation), never by the requestor's ownership — the
// whole point is letting a human unblock a write when the owner workspace is
// unavailable, so gating on ownership here would defeat the feature. Every
// OTHER mutation in this file must keep checking ownership; do not follow
// this method as a precedent for skipping authorizeMutation elsewhere.
func (a *authzManifestSvc) SetWriteDelegation(ctx context.Context, service string, env deploy.Env, delegateWorkspaceID string, grant bool, grantedBy, justification string) (deploy.Manifest, error) {
	return a.DeployManifestSvc.SetWriteDelegation(ctx, service, env, delegateWorkspaceID, grant, grantedBy, justification)
}
