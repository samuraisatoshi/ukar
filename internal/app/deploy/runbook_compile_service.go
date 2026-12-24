package depapp

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// runbook_compile_service.go — CD-DEPLOY-RUNBOOK-COMPILER W1-02.
// RunbookCompileService compiles a manifest into a deploy.CompiledRunbook.
// Pure over its inputs: same manifest + params ⇒ identical runbook (no clock,
// no randomness, no LLM). Every failure is fatal with context — a runbook
// compiled from incomplete data is worse than no runbook.

// CloudProjectResolver resolves the target cloud project for an env (the
// workspace CloudProjects registry). Optional: nil skips the existence check
// (unit tests); when wired, an unresolved project is a fatal compile error.
type CloudProjectResolver interface {
	ProjectFor(ctx context.Context, env deploy.Env) (string, error)
}

// CompileParams carries one compile request. RuntimePrefix and
// RuntimeOverrides come from the orchestrator workspace configuration
// (runtime_prefix / runtime_name_overrides) — the caller resolves them.
type CompileParams struct {
	Service          string
	Env              deploy.Env
	WorkspaceID      string
	RuntimePrefix    string
	RuntimeOverrides map[string]string
}

// RunbookCompileService orchestrates read → resolve → render → validate.
type RunbookCompileService struct {
	manifests deploy.ManifestRepo
	renderer  StepRenderer         // DIP: um renderer por workload type
	projects  CloudProjectResolver // optional
}

// NewRunbookCompileService wires the compile service. projects may be nil.
func NewRunbookCompileService(manifests deploy.ManifestRepo, renderer StepRenderer, projects CloudProjectResolver) *RunbookCompileService {
	return &RunbookCompileService{manifests: manifests, renderer: renderer, projects: projects}
}

// Compile builds the validated CompiledRunbook for (service, env).
// Fatal (never fallback): manifest missing, manifest structurally invalid,
// image empty for cloud-run, project unresolvable for the env (when a
// resolver is wired), renderer/aggregate invariant violations.
func (s *RunbookCompileService) Compile(ctx context.Context, p CompileParams) (deploy.CompiledRunbook, error) {
	if strings.TrimSpace(p.Service) == "" {
		return deploy.CompiledRunbook{}, fmt.Errorf("depapp: compile: service is required")
	}
	if !p.Env.Valid() {
		return deploy.CompiledRunbook{}, fmt.Errorf("depapp: compile: %w", deploy.ErrInvalidEnv)
	}

	m, err := s.manifests.GetManifest(ctx, p.Service, p.Env)
	if err != nil {
		return deploy.CompiledRunbook{}, fmt.Errorf("depapp: compile %s/%s: manifest read: %w (registre o manifest antes de compilar)", p.Service, p.Env, err)
	}
	if problems := m.Validate(); len(problems) > 0 {
		return deploy.CompiledRunbook{}, fmt.Errorf("depapp: compile %s/%s: %w: %s", p.Service, p.Env, deploy.ErrManifestInvalid, strings.Join(problems, "; "))
	}
	// Credential hygiene on ISOLATED values (review Critical 2): a literal env
	// var whose KEY names a credential, or whose VALUE looks like one, must be
	// a secret reference — fatal, never a silently compiled plaintext secret.
	for _, ev := range m.EnvVars {
		if ev.Secret {
			// Review Critical residual: pasting the secret VALUE where the
			// reference NAME belongs would persist plaintext. A real secret
			// name never looks like a credential — and never like a hex blob
			// (IsHexBlob only here; literal values legitimately carry SHAs).
			name, _, _ := splitSecretRef(ev.Value)
			if deploy.LooksLikeSecretValue(name) || deploy.IsHexBlob(name) {
				return deploy.CompiledRunbook{}, fmt.Errorf("depapp: compile %s/%s: %w: the reference of %q seems to hold the secret VALUE. Use the NAME in Secret Manager (name:version)", p.Service, p.Env, deploy.ErrManifestInvalid, ev.Key)
			}
			continue
		}
		if ev.PlaintextOK {
			// Explicit, auditable waiver: the owner asserts this env var is
			// not a credential despite its name/shape (ROUTING_KEY, AUTH=oidc).
			continue
		}
		if deploy.IsSensitiveEnvKey(ev.Key) && !deploy.IsProvablyNonCredentialValue(ev.Value) {
			return deploy.CompiledRunbook{}, fmt.Errorf("depapp: compile %s/%s: %w: env var %q has a credential name. Set secret=true with a name:version reference. If it is not a credential, set plaintext_ok=true (auditable waiver)", p.Service, p.Env, deploy.ErrManifestInvalid, ev.Key)
		}
		if deploy.LooksLikeSecretValue(ev.Value) {
			return deploy.CompiledRunbook{}, fmt.Errorf("depapp: compile %s/%s: %w: the value of %q looks like a plaintext credential. Set secret=true with a name:version reference", p.Service, p.Env, deploy.ErrManifestInvalid, ev.Key)
		}
	}
	if m.EffectiveWorkloadType() == deploy.WorkloadCloudRun && strings.TrimSpace(m.Image) == "" {
		return deploy.CompiledRunbook{}, fmt.Errorf("depapp: compile %s/%s: %w: manifest image is empty — materialize o baseline (reverse-engineer) ou defina a imagem", p.Service, p.Env, deploy.ErrManifestInvalid)
	}

	if s.projects != nil {
		project, perr := s.projects.ProjectFor(ctx, p.Env)
		if perr != nil || strings.TrimSpace(project) == "" {
			return deploy.CompiledRunbook{}, fmt.Errorf("depapp: compile %s/%s: %w: cloud project not resolved for the env. Register it with workspace.cloud-project-add: %v", p.Service, p.Env, deploy.ErrManifestInvalid, perr)
		}
	}

	// Runtime name: manifest override > orchestrator overrides map > prefix rule.
	runtimeName := deploy.NewRuntimeNaming(p.RuntimePrefix, p.RuntimeOverrides).Resolve(m)

	phases, err := s.renderer.Render(m, p.WorkspaceID, runtimeName)
	if err != nil {
		return deploy.CompiledRunbook{}, fmt.Errorf("depapp: compile %s/%s: render: %w", p.Service, p.Env, err)
	}
	return deploy.NewCompiledRunbook(p.Service, p.Env, runtimeName, phases)
}
