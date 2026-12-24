package deployhttp

// The manifest use-case port of the HTTP layer. Split out of deploy.go (LOC
// guardrail, CD-DEPLOY-MANIFEST-SET-SA): deploy.go keeps the other ports and the
// handler wiring.

import (
	"context"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// DeployManifestSvc is the manifest use-case surface used by the HTTP layer.
type DeployManifestSvc interface {
	Save(ctx context.Context, m deploy.Manifest) error
	Get(ctx context.Context, service string, env deploy.Env) (deploy.Manifest, error)
	List(ctx context.Context, env deploy.Env) ([]deploy.Manifest, error)
	Validate(ctx context.Context, service string, env deploy.Env) ([]string, error)
	Audit(ctx context.Context, service string, env deploy.Env) ([]string, error)
	AddEnvVar(ctx context.Context, service string, env deploy.Env, ev deploy.EnvVar) (deploy.Manifest, error)
	AddEnvVars(ctx context.Context, service string, env deploy.Env, evs []deploy.EnvVar) (deploy.Manifest, error)
	RemoveEnvVar(ctx context.Context, service string, env deploy.Env, key string) (deploy.Manifest, error)
	AddFlag(ctx context.Context, service string, env deploy.Env, f deploy.Flag) (deploy.Manifest, error)
	RemoveFlag(ctx context.Context, service string, env deploy.Env, name string) (deploy.Manifest, error)
	AddService(ctx context.Context, service string, env deploy.Env, svc deploy.ServiceSpec) (deploy.Manifest, error)
	AddServiceAccount(ctx context.Context, service string, env deploy.Env, sa string) (deploy.Manifest, error)
	AddIAM(ctx context.Context, service string, env deploy.Env, b deploy.IAMBinding) (deploy.Manifest, error)
	SetNetwork(ctx context.Context, service string, env deploy.Env, net deploy.NetworkSpec) (deploy.Manifest, error)
	AddSubscription(ctx context.Context, service string, env deploy.Env, sub string) (deploy.Manifest, error)
	RemoveSubscription(ctx context.Context, service string, env deploy.Env, sub string) (deploy.Manifest, error)
	AddParam(ctx context.Context, service string, env deploy.Env, p deploy.ParamRef) (deploy.Manifest, error)
	RemoveParam(ctx context.Context, service string, env deploy.Env, key string) (deploy.Manifest, error)
	SetWorkload(ctx context.Context, service string, env deploy.Env, w deploy.WorkloadSpec) (deploy.Manifest, error)
	SetUseGroups(ctx context.Context, service string, env deploy.Env, useGroups bool) (deploy.Manifest, error)
	GroupShow(ctx context.Context, service string, env deploy.Env, name string) (deploy.ServiceSpec, error)
	CopyToEnv(ctx context.Context, service string, sourceEnv, targetEnv deploy.Env) (deploy.Manifest, error)
	InfraVerify(ctx context.Context, service string, env deploy.Env) (validateProblems []string, auditFindings []string, err error)
	// SetOwnership replaces the EP-117 ownership markers on a manifest (owner,
	// consumers, platform_owned). Authorization is enforced by the authz decorator.
	SetOwnership(ctx context.Context, service string, env deploy.Env, own shared.Ownership) (deploy.Manifest, error)
	// SetWriteDelegation grants (grant=true) or revokes (grant=false) delegated
	// write access for delegateWorkspaceID (Decision D, 2026-08-29) — the only
	// exception to the EP-117 write hard-block. SECURITY-CRITICAL: this call is
	// authorized SOLELY by handleManifestSetWriteDelegation's by_human=true gate,
	// not by ownership — the authz decorator deliberately does NOT re-check
	// ownership for this method (see authzManifestSvc.SetWriteDelegation). Never
	// call this from anywhere else in the codebase. grantedBy (the requestor
	// workspace) and justification are recorded in the DelegationAudit trail
	// (post-review fix, 2026-08-29); ignored when grant=false except to locate
	// the record being revoked.
	SetWriteDelegation(ctx context.Context, service string, env deploy.Env, delegateWorkspaceID string, grant bool, grantedBy, justification string) (deploy.Manifest, error)
	// ChangeServiceAccount applies set-sa or remove-sa to the stored manifest and
	// returns the change (old list and new list). A dry run writes nothing.
	// CD-DEPLOY-MANIFEST-SET-SA; the authz decorator checks write authority.
	ChangeServiceAccount(ctx context.Context, service string, env deploy.Env, op depapp.AccountOp, sa string, dryRun bool) (depapp.AccountResult, error)
	// Retire copies the manifest to the archive, deletes it, removes the graph entity of the
	// service and writes the audit entry (CD-DEPLOY-MANIFEST-RETIRE). The authz decorator
	// checks write authority, for a dry run too.
	Retire(ctx context.Context, req depapp.RetireRequest) (depapp.RetireResult, error)
}
