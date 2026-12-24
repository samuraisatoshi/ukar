package ibom

// DependencyType classifies a resource a service depends on.
type DependencyType string

const (
	DependencyEnvVar     DependencyType = "env_var"
	DependencySecret     DependencyType = "secret"
	DependencyParameter  DependencyType = "parameter"
	DependencyBucket     DependencyType = "bucket"
	DependencyQueue      DependencyType = "queue"
	DependencyPubSub     DependencyType = "pubsub"
	DependencyServiceURL DependencyType = "service_url"
	DependencyPort       DependencyType = "port"
)

// Valid reports whether t is a recognised dependency type.
func (t DependencyType) Valid() bool {
	switch t {
	case DependencyEnvVar, DependencySecret, DependencyParameter,
		DependencyBucket, DependencyQueue, DependencyPubSub,
		DependencyServiceURL, DependencyPort:
		return true
	}
	return false
}

// IbomStatus is the reconciliation outcome.
type IbomStatus string

const (
	StatusPass IbomStatus = "PASS"
	StatusWarn IbomStatus = "WARN"
	StatusFail IbomStatus = "FAIL"
)

// ResourceStatus is the live-check outcome for a single cloud resource.
type ResourceStatus string

const (
	ResourceExists  ResourceStatus = "EXISTS"
	ResourceMissing ResourceStatus = "MISSING"
	ResourceError   ResourceStatus = "ERROR"
)

// VerifyStatus is the overall result of an infra verification run.
type VerifyStatus string

const (
	VerifyPass VerifyStatus = "PASS"
	VerifyFail VerifyStatus = "FAIL"
)

// CodeDependency is a dependency detected in source code.
type CodeDependency struct {
	Type       DependencyType
	Name       string
	SourceFile string
	Line       int
}

// ManifestDeclaration is a resource declared in deploy.ukar.yaml.
type ManifestDeclaration struct {
	Type           DependencyType
	Name           string
	ProviderSource string
}

// ReconciliationEntry is a matched (code <-> manifest) dependency.
type ReconciliationEntry struct {
	Type DependencyType
	Name string
}

// ReconciliationResult holds the outcome of reconciling code vs manifest.
type ReconciliationResult struct {
	Matched           []ReconciliationEntry
	MissingInManifest []CodeDependency
	MissingInCode     []ManifestDeclaration
}

// ResourceVerification is the live-check result for one cloud resource.
type ResourceVerification struct {
	Type   string
	Name   string
	Status ResourceStatus
	Detail string
}

// InfraVerifyDeclaration is a resource to be verified against a cloud provider.
type InfraVerifyDeclaration struct {
	Type        string
	Name        string
	ProviderRef string
}

// InfraVerifyResult is the outcome of verifying all declared resources.
type InfraVerifyResult struct {
	Provider      string
	Project       string
	Verifications []ResourceVerification
	ExistsCount   int
	MissingCount  int
	ErrorCount    int
	Status        VerifyStatus
}

// BillOfMaterials is the aggregate root. It holds the full reconciliation
// report for one workspace/project at a point in time.
//
// INV-1: MissingInManifest subset of CodeDependencies
// INV-2: MissingInCode subset of ManifestDeclarations
// INV-3: Status=FAIL => len(MissingInManifest) > 0
// INV-4: Status=PASS => len(MissingInManifest) == 0
type BillOfMaterials struct {
	Project              string
	Provider             string
	Services             []string
	CodeDependencies     []CodeDependency
	ManifestDeclarations []ManifestDeclaration
	Reconciliation       ReconciliationResult
	Status               IbomStatus
	Errors               []string
	Warnings             []string
}

// InfraVerifier is the domain port for checking whether declared cloud
// resources actually exist in the provider. Implemented by infra adapters.
// Fail-fast: returns error if credentials are absent or provider is unreachable.
type InfraVerifier interface {
	// Provider returns the provider identifier (e.g. "gcp", "aws").
	Provider() string
	// Verify checks each declaration and returns the verification result.
	// Returns non-nil error only for unrecoverable failures (missing credentials,
	// unreachable provider). Individual resource failures are in Verifications.
	Verify(project string, declarations []InfraVerifyDeclaration) (InfraVerifyResult, error)
}

// BuiltinEnvVars lists runtime-injected variables excluded from reconciliation.
var BuiltinEnvVars = map[string]struct{}{
	"PATH": {}, "HOME": {}, "USER": {}, "SHELL": {}, "TERM": {}, "LANG": {},
	"NODE_ENV": {}, "PORT": {}, "HOST": {}, "HOSTNAME": {},
	"TZ": {}, "PWD": {}, "OLDPWD": {}, "TMPDIR": {},
	"CI": {}, "DEBUG": {}, "VERBOSE": {}, "LOG_LEVEL": {},
	"DAGGER_SESSION_TOKEN": {}, "DAGGER_SESSION_PORT": {},
	"GRPC_HOST": {}, "GRPC_PORT": {},
	"OTEL_EXPORTER_OTLP_ENDPOINT": {}, "OTEL_EXPORTER_OTLP_PROTOCOL": {},
	"OTEL_SDK_DISABLED": {}, "OTEL_TRACES_EXPORTER": {}, "OTEL_LOG_LEVEL": {},
	"DRY_RUN": {}, "SKIP_TESTS": {}, "FORCE": {},
}

// IsBuiltin reports whether name is a built-in env var.
func IsBuiltin(name string) bool {
	_, ok := BuiltinEnvVars[name]
	return ok
}
