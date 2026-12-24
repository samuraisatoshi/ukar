package deployhttp

// preflight_cloud_checks.go — CD-DEPLOY-PREFLIGHT-CLOUD W2-02. Extends
// deploy.preflight with the 5 REAL cloud checks (deploy.CloudPreflight port)
// against the project resolved from the scope workspace's CloudProjects
// registry. Greenfield is first-class: resources the deployment runbook
// creates surface as will-create and never block; a missing credential or an
// unregistered project is a hard fail whose Detail carries the exact
// remediation command. Split out of preflight.go (LOC hotspot, same pattern
// as scoping.go).

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// CloudProjectResolver resolves the target cloud project for an env from the
// scope workspace registry (workspace.cloud-project-add). Declared locally so
// the handler depends on exactly what it needs (ISP); the composition root
// satisfies this and the compiler's depapp.CloudProjectResolver with the same
// implementation.
type CloudProjectResolver interface {
	ProjectFor(ctx context.Context, env deploy.Env) (string, error)
}

// cloudPreflightChecks runs the cloud-real checks for (service, env) and
// reports whether they allow the deploy (fail blocks; will-create does not).
// A nil factory reports a single skip check — the data-only preflight keeps
// working on cores without cloud wiring (unit tests, air-gapped).
func (h *DeployHandlers) cloudPreflightChecks(r *http.Request, service string, env deploy.Env) ([]preflightCheck, bool) {
	if h.d.CloudPreflightFactory == nil {
		return []preflightCheck{{Name: "cloud-preflight", Status: "skip", Detail: "cloud preflight not configured"}}, true
	}
	requestor, scope := h.requestorAndScope(r)
	port, projects := h.d.CloudPreflightFactory(requestor, scope)
	ctx := r.Context()

	project, err := projects.ProjectFor(ctx, env)
	if err != nil || strings.TrimSpace(project) == "" {
		detail := "cloud project não registrado para o env — registre via workspace.cloud-project-add"
		if err != nil {
			detail = err.Error()
		}
		return []preflightCheck{{Name: "cloud-project", Status: "fail", Detail: detail}}, false
	}

	m, err := h.manifest(r).Get(ctx, service, env)
	if err != nil {
		return []preflightCheck{{Name: "cloud-preflight", Status: "fail", Detail: "manifest read: " + err.Error()}}, false
	}

	results := []deploy.CloudCheck{
		port.CheckAPIs(ctx, project, requiredAPIs(m)),
		port.CheckSecrets(ctx, project, secretNames(m)),
		port.CheckServiceAccount(ctx, project, runtimeSA(m)),
		port.CheckImage(ctx, project, m.Image),
		port.CheckDrift(ctx, project, service, env),
		port.CheckParams(ctx, project, m.Params),
	}
	ok := true
	checks := make([]preflightCheck, 0, len(results))
	for _, c := range results {
		if c.Blocks() {
			ok = false
		}
		checks = append(checks, preflightCheck{Name: c.Name, Status: string(c.Status), Detail: c.Detail})
	}
	return checks, ok
}

// requiredAPIs mirrors the compiler's apis phase (gcloud_renderer.apisPhase):
// the preflight checks exactly the set the runbook will enable.
func requiredAPIs(m deploy.Manifest) []string {
	apis := []string{"run.googleapis.com", "artifactregistry.googleapis.com"}
	if len(secretNames(m)) > 0 {
		apis = append(apis, "secretmanager.googleapis.com")
	}
	if len(m.Subscriptions) > 0 {
		apis = append(apis, "pubsub.googleapis.com")
	}
	if len(m.Params) > 0 {
		apis = append(apis, "parametermanager.googleapis.com")
	}
	sort.Strings(apis)
	return apis
}

// secretNames extracts the Secret Manager NAMES referenced by the manifest
// ("name:version" refs, version optional). Empty refs are skipped here — the
// compiler is the authority that rejects them as fatal.
func secretNames(m deploy.Manifest) []string {
	var names []string
	seen := map[string]bool{}
	for _, ev := range m.EnvVars {
		if !ev.Secret {
			continue
		}
		name := ev.Value
		if i := strings.IndexByte(name, ':'); i >= 0 {
			name = name[:i]
		}
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// runtimeSA returns the runtime service account. Cloud Run accepts one; the
// compiler rejects manifests with more than one, so checking the first is
// sufficient here.
func runtimeSA(m deploy.Manifest) string {
	if len(m.ServiceAccounts) == 0 {
		return ""
	}
	return m.ServiceAccounts[0]
}
