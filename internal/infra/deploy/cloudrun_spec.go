package deploy

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// ── Validation patterns ───────────────────────────────────────────────────────

var saEmailRe = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.iam\.gserviceaccount\.com$`)
var secretVersionRe = regexp.MustCompile(`^projects/[^/]+/secrets/[^/]+/versions/(\d+)$`)

// ── DTOs ──────────────────────────────────────────────────────────────────────

// CloudRunSpecParams holds all inputs for spec generation.
type CloudRunSpecParams struct {
	OutputDir            string
	JobName              string
	ProjectID            string
	Region               string
	ImageDigest          string // must be sha256:[a-f0-9]{64}
	ServiceAccountEmail  string
	Environment          string // dev | staging | production
	Secrets              []string // ENV=projects/P/secrets/N/versions/V
	VPCConnector         string   // required for staging/production
}

// SecretBinding pairs a secret resource path with its required IAM role.
type SecretBinding struct {
	Secret string
	Role   string
}

// SARouteEnvelope holds SA email, roles, and per-secret bindings for preflight.
type SARouteEnvelope struct {
	ServiceAccountEmail string
	Roles               []string
	PerSecretBindings   []SecretBinding
}

// CloudRunSpecResult holds the spec path and role envelope.
type CloudRunSpecResult struct {
	SpecPath      string
	SARouteEnvelope SARouteEnvelope
}

// parsedSecret holds a parsed secret ref.
type parsedSecret struct {
	EnvVarName         string
	SecretResourcePath string
	SecretName         string
	Version            string
}

// ── GenerateCloudRunSpec ──────────────────────────────────────────────────────

// GenerateCloudRunSpec validates inputs, generates cloudrunjob.yaml, and returns SA Role Envelope.
func GenerateCloudRunSpec(params CloudRunSpecParams) (*CloudRunSpecResult, error) {
	if err := validateSpecParams(params); err != nil {
		return nil, err
	}

	secrets, err := parseSecrets(params.Secrets)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(params.OutputDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir %s: %w", params.OutputDir, err)
	}

	jobSpec := buildJobSpec31(params, secrets)
	envelope := buildSAEnvelope(params, secrets)
	envelopeComment := buildEnvelopeComment(envelope)

	specYAML, err := yaml.Marshal(jobSpec)
	if err != nil {
		return nil, fmt.Errorf("marshal cloudrunjob.yaml: %w", err)
	}

	fullContent := string(specYAML) + "\n" + envelopeComment + "\n"
	specPath := filepath.Join(params.OutputDir, "cloudrunjob.yaml")

	if err := os.WriteFile(specPath, []byte(fullContent), 0o644); err != nil {
		return nil, fmt.Errorf("write cloudrunjob.yaml: %w", err)
	}

	return &CloudRunSpecResult{SpecPath: specPath, SARouteEnvelope: envelope}, nil
}

// ── Validation ────────────────────────────────────────────────────────────────

func validateSpecParams(params CloudRunSpecParams) error {
	if !sha256DigestRe.MatchString(params.ImageDigest) {
		return fmt.Errorf("[image_digest] must be sha256:[a-f0-9]{64}, got %q", params.ImageDigest)
	}
	if !saEmailRe.MatchString(params.ServiceAccountEmail) {
		return fmt.Errorf("[service_account_email] invalid format: %q", params.ServiceAccountEmail)
	}
	env := strings.ToLower(params.Environment)
	if env != "dev" && env != "staging" && env != "production" {
		return fmt.Errorf("[environment] must be dev|staging|production, got %q", params.Environment)
	}
	if env != "dev" && strings.TrimSpace(params.VPCConnector) == "" {
		return fmt.Errorf("[vpc_connector] is required for environment %q", params.Environment)
	}
	return nil
}

func parseSecrets(rawSecrets []string) ([]parsedSecret, error) {
	result := make([]parsedSecret, 0, len(rawSecrets))
	for i, s := range rawSecrets {
		eqIdx := strings.Index(s, "=")
		if eqIdx == -1 {
			return nil, fmt.Errorf("[secrets[%d]] must be ENV_VAR=projects/P/secrets/NAME/versions/N, got %q", i, s)
		}
		envVar := s[:eqIdx]
		secretPath := s[eqIdx+1:]

		m := secretVersionRe.FindStringSubmatch(secretPath)
		if m == nil {
			return nil, fmt.Errorf("[secrets[%d]] secret path %q: version must be numeric (projects/P/secrets/N/versions/123)", i, secretPath)
		}

		parts := strings.Split(secretPath, "/")
		secretsIdx := indexOf(parts, "secrets")
		secretName := parts[secretsIdx+1]

		result = append(result, parsedSecret{
			EnvVarName:         envVar,
			SecretResourcePath: secretPath,
			SecretName:         secretName,
			Version:            m[1],
		})
	}
	return result, nil
}

// ── YAML builders ─────────────────────────────────────────────────────────────

func buildJobSpec31(params CloudRunSpecParams, secrets []parsedSecret) map[string]any {
	containerDef := map[string]any{"image": params.ImageDigest}
	if len(secrets) > 0 {
		envVars := make([]map[string]any, 0, len(secrets))
		for _, s := range secrets {
			envVars = append(envVars, map[string]any{
				"name": s.EnvVarName,
				"valueFrom": map[string]any{
					"secretKeyRef": map[string]any{
						"name":    s.SecretName,
						"version": s.Version,
					},
				},
			})
		}
		containerDef["env"] = envVars
	}

	templateMeta := map[string]any{}
	if params.VPCConnector != "" {
		templateMeta["annotations"] = map[string]any{
			"run.googleapis.com/vpc-access-connector": params.VPCConnector,
			"run.googleapis.com/vpc-access-egress":    "all-traffic",
		}
	}

	templateSpec := map[string]any{
		"maxRetries":         0,
		"serviceAccountName": params.ServiceAccountEmail,
		"containers":         []map[string]any{containerDef},
	}

	template := map[string]any{"spec": templateSpec}
	if len(templateMeta) > 0 {
		template["metadata"] = templateMeta
	}

	return map[string]any{
		"apiVersion": "run.googleapis.com/v1",
		"kind":       "Job",
		"metadata": map[string]any{
			"name":      params.JobName,
			"namespace": params.ProjectID,
		},
		"spec": map[string]any{"template": template},
	}
}

func buildSAEnvelope(params CloudRunSpecParams, secrets []parsedSecret) SARouteEnvelope {
	bindings := make([]SecretBinding, 0, len(secrets))
	for _, s := range secrets {
		resource := s.SecretResourcePath[:strings.Index(s.SecretResourcePath, "/versions/")]
		bindings = append(bindings, SecretBinding{
			Secret: resource,
			Role:   "roles/secretmanager.secretAccessor",
		})
	}
	return SARouteEnvelope{
		ServiceAccountEmail: params.ServiceAccountEmail,
		Roles:               []string{"roles/run.invoker", "roles/run.jobs.get", "roles/run.jobs.create", "roles/run.jobs.update"},
		PerSecretBindings:   bindings,
	}
}

func buildEnvelopeComment(env SARouteEnvelope) string {
	lines := []string{
		"# UKAR SA Role Envelope — for deploy-preflight validation",
		fmt.Sprintf("# serviceAccountEmail: %s", env.ServiceAccountEmail),
		"# roles:",
	}
	for _, r := range env.Roles {
		lines = append(lines, fmt.Sprintf("#   - %s", r))
	}
	if len(env.PerSecretBindings) > 0 {
		lines = append(lines, "# perSecretBindings:")
		for _, b := range env.PerSecretBindings {
			lines = append(lines, fmt.Sprintf("#   - secret: %s", b.Secret))
			lines = append(lines, fmt.Sprintf("#     role: %s", b.Role))
		}
	}
	return strings.Join(lines, "\n")
}

func indexOf(slice []string, val string) int {
	for i, s := range slice {
		if s == val {
			return i
		}
	}
	return -1
}
