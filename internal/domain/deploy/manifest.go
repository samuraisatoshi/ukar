package deploy

import (
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// WorkloadType classifies the deployment target, allowing the framework to
// adapt pipeline generation, manifest validation, and deploy gates per type.
type WorkloadType string

const (
	// WorkloadCloudRun targets GCP Cloud Run (container image required).
	WorkloadCloudRun WorkloadType = "cloud-run"
	// WorkloadGoBinary targets a cross-platform Go binary distributed via
	// Azure Artifacts npm packages or direct archives.
	WorkloadGoBinary WorkloadType = "go-binary"
	// WorkloadStaticSite targets a static site (CDN / object storage).
	WorkloadStaticSite WorkloadType = "static-site"
)

// ServiceSpec describes a backing service dependency for the deployment.
type ServiceSpec struct {
	// Name is the service identifier (e.g. "redis", "postgres").
	Name string
	// Version is the required version constraint (may be empty).
	Version string
}

// EnvVar is a single environment variable injected into the workload.
type EnvVar struct {
	// Key is the environment variable name.
	Key string
	// Value is the literal value. Must be non-empty when Secret is false.
	Value string
	// Secret, when true, marks Value as a secret reference rather than a
	// plaintext literal. Secret references may have an empty Value pending
	// resolution at runtime.
	Secret bool
	// PlaintextOK is the explicit, auditable waiver for the credential-name
	// heuristic (IsSensitiveEnvKey): the manifest owner asserts this env var
	// is NOT a credential even though its name looks like one (ROUTING_KEY,
	// AUTH=oidc). Never set it to ship an actual secret — use Secret instead.
	PlaintextOK bool `json:"plaintext_ok,omitempty"`
}

// Masked returns a presentation-safe copy: when Secret is true, Value is
// replaced with shared.MaskedValue. Transport boundaries MUST call this.
func (ev EnvVar) Masked() EnvVar {
	ev.Value = shared.SecretRef{Sensitive: ev.Secret}.Masked(ev.Value)
	return ev
}

// ParamRef declares a service's dependency on an externally-versioned
// configuration resource (e.g. a GCP Parameter Manager parameter) that the
// running service reads directly via API — never injected as an env var.
//
// Unlike EnvVar, ParamRef carries no Value: the referenced resource's content
// is opaque to the manifest and may change independently of any deploy (the
// resource has its own version history and rollback, owned entirely outside
// the deploy pipeline). For this reason ParamRef is intentionally NOT a
// variant of EnvVar/ConfigKey and MUST NOT be treated as one — CheckKeyParity
// and CheckOwnershipParity operate on EnvVars only; a ParamRef's value
// diverging across envs or over time is expected behaviour, not drift.
type ParamRef struct {
	// Key is the logical name the service uses to identify the dependency.
	Key string
	// Reference identifies the externally-versioned resource (e.g. the
	// Parameter Manager parameter name/path). Never a value.
	Reference string
}

// Flag is a feature flag or launch-darkly style toggle applied to the service.
type Flag struct {
	// Name is the unique flag identifier.
	Name string
	// Enabled is the desired state of the flag.
	Enabled bool
}

// IAMBinding grants a role to a member on the service's resource.
type IAMBinding struct {
	// Member is the IAM principal (e.g. "serviceAccount:sa@project.iam…").
	Member string
	// Role is the IAM role to grant (e.g. "roles/run.invoker").
	Role string
}

// NetworkSpec contains networking configuration for the workload.
type NetworkSpec struct {
	// VPC is the VPC network name (may be empty for default).
	VPC string
	// Subnet is the subnet name within the VPC (may be empty).
	Subnet string
	// IngressInternal, when true, restricts ingress to internal traffic only.
	IngressInternal bool
}

// WorkloadSpec describes the compute resources required by the service.
type WorkloadSpec struct {
	// CPU is the CPU allocation (e.g. "1", "2", "1000m").
	CPU string
	// Memory is the memory allocation (e.g. "512Mi", "1Gi").
	Memory string
	// MinInstances is the minimum number of running instances (≥0).
	MinInstances int
	// MaxInstances is the maximum number of running instances (≥1 if set).
	MaxInstances int
}

// Manifest is the aggregate root for the deploy context. It describes the
// complete desired state of a service deployment into a specific environment.
//
// The struct carries no behaviour that depends on wall-clock time; callers
// supply any timestamps via the application layer.
type Manifest struct {
	// WorkloadType classifies the deployment target. Defaults to WorkloadCloudRun
	// when empty for backward compatibility. See EffectiveWorkloadType.
	WorkloadType WorkloadType `json:"workload_type,omitempty"`
	// Service is the LOGICAL service name — the governance key (manifest,
	// ownership, graph, pipeline). The physical runtime name is derived: see
	// RuntimeName and ResolveRuntimeName.
	Service string
	// RuntimeName optionally overrides the physical service name when the
	// orchestrator's runtime_prefix convention does not apply (e.g. logical
	// core-api → physical acme-api-backend). Empty = prefix + Service.
	RuntimeName string `json:"runtime_name,omitempty"`
	// AuthMode declares how callers are authenticated (CD-DEPLOY-LIVE-INGRESS-AUTH). Empty is unknown.
	AuthMode AuthMode `json:"auth_mode,omitempty"`
	// Env is the target deployment environment.
	Env Env
	// Image is the container image reference including tag or digest.
	// Required for WorkloadCloudRun; optional for other workload types.
	Image string
	// Services lists backing service dependencies.
	Services []ServiceSpec
	// EnvVars lists environment variables to inject into the workload.
	EnvVars []EnvVar
	// Params lists dependencies on externally-versioned configuration
	// resources (see ParamRef). Additive field: NewManifest does not set it
	// (defaults to nil) to keep the constructor's signature backward
	// compatible; callers that need Params set it directly on the struct.
	Params []ParamRef
	// Flags lists feature flags to apply.
	Flags []Flag
	// IAM lists IAM bindings to apply.
	IAM []IAMBinding
	// ServiceAccounts lists service account email addresses bound to the
	// workload.
	ServiceAccounts []string
	// Subscriptions lists Pub/Sub subscription names to configure.
	Subscriptions []string
	// Network holds networking configuration.
	Network NetworkSpec
	// Workload holds compute resource configuration.
	Workload WorkloadSpec
	// UseGroups, when true, enables workload identity group membership.
	UseGroups bool
	// Ownership carries the EP-117 shared-governance markers (owner_workspace_id,
	// consumers, platform_owned). Embedded so its fields persist flat in the JSONB
	// payload and can be accessed directly (m.OwnerWorkspaceID, m.Consumers, ...).
	shared.Ownership
}

// NewManifest constructs a validated Manifest with defensive copies of all
// slice fields.
//
// Validation rules:
//   - service must be non-empty (ErrEmptyService).
//   - env must be a recognised value (ErrInvalidEnv).
//
// All slice arguments are copied so later mutation of the input does not affect
// the returned manifest.
func NewManifest(
	service string,
	env Env,
	image string,
	services []ServiceSpec,
	envVars []EnvVar,
	flags []Flag,
	iam []IAMBinding,
	serviceAccounts []string,
	subscriptions []string,
	network NetworkSpec,
	workload WorkloadSpec,
	useGroups bool,
) (Manifest, error) {
	if service == "" {
		return Manifest{}, ErrEmptyService
	}
	if !env.Valid() {
		return Manifest{}, ErrInvalidEnv
	}

	svcsCopy := make([]ServiceSpec, len(services))
	copy(svcsCopy, services)

	varsCopy := make([]EnvVar, len(envVars))
	copy(varsCopy, envVars)

	flagsCopy := make([]Flag, len(flags))
	copy(flagsCopy, flags)

	iamCopy := make([]IAMBinding, len(iam))
	copy(iamCopy, iam)

	saCopy := make([]string, len(serviceAccounts))
	copy(saCopy, serviceAccounts)

	subsCopy := make([]string, len(subscriptions))
	copy(subsCopy, subscriptions)

	return Manifest{
		Service:         service,
		Env:             env,
		Image:           image,
		Services:        svcsCopy,
		EnvVars:         varsCopy,
		Flags:           flagsCopy,
		IAM:             iamCopy,
		ServiceAccounts: saCopy,
		Subscriptions:   subsCopy,
		Network:         network,
		Workload:        workload,
		UseGroups:       useGroups,
	}, nil
}

// Validate returns a list of human-readable problem descriptions for all
// structural issues found in the manifest. An empty slice means the manifest
// is valid. It does not return ErrManifestInvalid — callers that need a
// sentinel should check len(problems) > 0.
//
// Rules checked:
//   - A non-Secret EnvVar must have a non-empty Value.
//   - Each IAMBinding must have non-empty Member and Role.
//   - WorkloadSpec.MaxInstances, when positive, must be >= MinInstances.
func (m Manifest) Validate() []string {
	var problems []string

	if msg := ValidateWorkloadType(m.WorkloadType); msg != "" {
		problems = append(problems, msg)
	}
	if msg := ValidateAuthMode(m.AuthMode); msg != "" {
		problems = append(problems, msg)
	}

	for i, ev := range m.EnvVars {
		if !ev.Secret && ev.Value == "" {
			problems = append(problems,
				fmt.Sprintf("env var[%d] %q: non-secret env var must have a value", i, ev.Key))
		}
	}

	for i, b := range m.IAM {
		if b.Member == "" {
			problems = append(problems,
				fmt.Sprintf("iam binding[%d]: member must not be empty", i))
		}
		if b.Role == "" {
			problems = append(problems,
				fmt.Sprintf("iam binding[%d]: role must not be empty", i))
		}
	}

	for i, p := range m.Params {
		if p.Key == "" {
			problems = append(problems,
				fmt.Sprintf("param[%d]: key must not be empty", i))
		}
		if p.Reference == "" {
			problems = append(problems,
				fmt.Sprintf("param[%d] %q: reference must not be empty", i, p.Key))
		}
	}

	if m.Workload.MaxInstances > 0 && m.Workload.MaxInstances < m.Workload.MinInstances {
		problems = append(problems,
			fmt.Sprintf("workload: max_instances (%d) must be >= min_instances (%d)",
				m.Workload.MaxInstances, m.Workload.MinInstances))
	}

	return problems
}

// EffectiveWorkloadType returns the manifest's WorkloadType, defaulting to
// WorkloadCloudRun when unset (backward compatibility with pre-EP-101 manifests).
func (m Manifest) EffectiveWorkloadType() WorkloadType {
	if m.WorkloadType == "" {
		return WorkloadCloudRun
	}
	return m.WorkloadType
}

// validWorkloadTypes is the set of accepted WorkloadType values.
var validWorkloadTypes = map[WorkloadType]bool{
	WorkloadCloudRun:   true,
	WorkloadGoBinary:   true,
	WorkloadStaticSite: true,
}

// ValidateWorkloadType returns an error string when wt is unknown, or "" when valid.
// An empty wt is accepted (defaults to cloud-run via EffectiveWorkloadType).
func ValidateWorkloadType(wt WorkloadType) string {
	if wt == "" {
		return ""
	}
	if !validWorkloadTypes[wt] {
		return fmt.Sprintf("unknown workload_type %q — valid values: cloud-run, go-binary, static-site", wt)
	}
	return ""
}
