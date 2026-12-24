package main

import (
	"context"
	"fmt"
	"os"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	gcpinfra "github.com/samuraisatoshi/ukar/internal/infra/gcp"
	deployhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"

	"github.com/jackc/pgx/v5/pgxpool"
)

// deploy_preflight_cloud.go — composition-root wiring for the cloud-real
// preflight (CD-DEPLOY-PREFLIGHT-CLOUD W2-02). Builds, per request, the
// deploy.CloudPreflight port (GcloudPreflight) plus the env→project resolver
// from the SCOPE workspace's CloudProjects registry. Drift audits the TARGET
// service only, via the READ-ONLY live-config reader — never the apply-style
// CloudReconciler (invariant 1), and never the env-wide Audit (review Major:
// a sibling service's read failure must not block this service's deploy).

// scopedCloudProjects resolves env→project lazily at call time (same registry
// the runbook compiler reads via workspaceCloudProjects — that one holds a
// preloaded *workspace.Workspace; preflight loads by scope id instead).
type scopedCloudProjects struct {
	ws    workspaceFinder
	scope string
}

func (r scopedCloudProjects) ProjectFor(ctx context.Context, env deploy.Env) (string, error) {
	w, err := r.ws.FindByID(ctx, r.scope)
	if err != nil {
		return "", fmt.Errorf("preflight: workspace %q lookup failed: %w", r.scope, err)
	}
	if w == nil {
		return "", fmt.Errorf("preflight: workspace %q not found", r.scope)
	}
	for _, cp := range w.CloudProjects {
		if cp.Env == string(env) {
			return cp.ID, nil
		}
	}
	return "", fmt.Errorf("no cloud project registered for env %q in workspace %q (workspace.cloud-project-add)", env, r.scope)
}

// preflightRegion mirrors CloudReconciler.region(): GCP_REGION env → default.
// The manifest does not carry a region today — region is a run parameter of
// the compiled runbook; if that changes, derive from the manifest here too.
func preflightRegion() string {
	if v := os.Getenv("GCP_REGION"); v != "" {
		return v
	}
	return "us-central1"
}

// newCloudPreflightFactory returns the DeployDeps.CloudPreflightFactory. The
// manifest repo is wrapped with the EP-117 read filter (same as the compiler
// factory) so a component's preflight never reads sibling services' manifests.
func newCloudPreflightFactory(pool *pgxpool.Pool, ws workspaceFinder, live deploy.LiveConfigReader) func(requestor, scope string) (deploy.CloudPreflight, deployhttp.CloudProjectResolver) {
	return func(requestor, scope string) (deploy.CloudPreflight, deployhttp.CloudProjectResolver) {
		resolver := scopedCloudProjects{ws: ws, scope: scope}
		repo := deployhttp.NewAuthzManifestReadRepo(postgres.NewPgDeployManifestRepo(pool, scope), requestor, scope)
		drift := func(ctx context.Context, project, service string, env deploy.Env) ([]string, error) {
			m, err := repo.GetManifest(ctx, service, env)
			if err != nil {
				return nil, fmt.Errorf("drift: manifest %s/%s: %w", service, env, err)
			}
			// Cloud Run knows the PHYSICAL name (deploy.RuntimeNaming, as in compile).
			// A workspace lookup failure keeps the logical name (frozen behavior).
			naming := deploy.NewRuntimeNaming("", nil)
			if m.RuntimeName == "" {
				if n, nerr := (workspaceRuntimeNaming{ws: ws, scope: scope}).Naming(ctx); nerr == nil {
					naming = n
				}
			}
			runtimeName := naming.Resolve(m)
			liveCfg, err := live.ReadService(ctx, project, preflightRegion(), runtimeName)
			if err != nil {
				return nil, fmt.Errorf("drift: live read %s: %w", runtimeName, err)
			}
			keys := make([]string, 0, len(m.EnvVars))
			for _, ev := range m.EnvVars {
				if ev.Key != "" {
					keys = append(keys, ev.Key)
				}
			}
			return deploy.AuditService(runtimeName, keys, liveCfg).Gaps, nil
		}
		return gcpinfra.NewGcloudPreflight(drift), resolver
	}
}
