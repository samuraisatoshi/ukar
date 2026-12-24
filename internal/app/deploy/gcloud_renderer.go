package depapp

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// gcloud_renderer.go — CD-DEPLOY-RUNBOOK-COMPILER W1-03 (endurecido pelo code
// review: manifest values are UNTRUSTED INPUT — a workspace owner writes them
// and a human operator executes the rendered commands locally).
// Safety rules, by construction:
//   - EVERY interpolated value goes through shellQuote (POSIX single-quote
//     wrapping) — fmt %q is NOT shell quoting ($, backtick and ' survive it);
//   - identifiers (env keys, service/runtime names, secret names, SA emails,
//     subscriptions) must match strict charsets — violation is a fatal render
//     error, never a silently quoted oddity;
//   - the --set-env-vars delimiter is chosen dynamically from a candidate list
//     so values containing '@' (emails, URIs) never corrupt the split; no
//     usable delimiter is a fatal error.
// Idempotency: create-like steps are `describe || create`; update-like verbs
// are natively idempotent — greenfield and brownfield share one runbook.

// ErrUnsupportedWorkload is returned for workload types the renderer set does
// not cover yet (go-binary, static-site — future cards of the epic).
var ErrUnsupportedWorkload = fmt.Errorf("depapp: workload type not supported by the runbook compiler yet")

// ErrUnrenderable marks manifest data that cannot be rendered safely (bad
// identifier charset, no usable env-var delimiter, multiple runtime SAs).
var ErrUnrenderable = fmt.Errorf("depapp: manifest data cannot be rendered safely")

// StepRenderer renders manifest phases for one workload type (DIP: the compile
// service depends on this, not on a concrete renderer).
type StepRenderer interface {
	Render(m deploy.Manifest, workspaceID, runtimeName string) ([]deploy.CompiledPhase, error)
}

// GcloudStepRenderer renders manifest-derived phases for WorkloadCloudRun.
type GcloudStepRenderer struct{}

// NewGcloudStepRenderer returns the Cloud Run renderer.
func NewGcloudStepRenderer() *GcloudStepRenderer { return &GcloudStepRenderer{} }

const (
	defaultStepTimeout = 300
	deployStepTimeout  = 900
)

var (
	// envKeyRe: POSIX env var name.
	envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// nameRe: GCP resource-ish identifiers (services, secrets, subscriptions,
	// runtime names). Conservative on purpose.
	nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	// saRe: service-account email.
	saRe = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$`)
	// iamMemberRe: IAM principal (type:identifier) or allUsers/allAuthenticatedUsers.
	iamMemberRe = regexp.MustCompile(`^(allUsers|allAuthenticatedUsers|[a-zA-Z]+:[A-Za-z0-9._@-]+)$`)
	// iamRoleRe: roles/x.y or projects/custom roles.
	iamRoleRe = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	// secretVersionRe: numeric version or latest — nothing else (review Major:
	// a free-form version smuggles ",KEY=ref" pairs past parity/scan).
	secretVersionRe = regexp.MustCompile(`^([0-9]+|latest)$`)
)

// shellQuote wraps s in POSIX single quotes; embedded single quotes become
// '\” — the ONLY safe shell quoting (nothing expands inside single quotes).
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Render produces the ordered canonical phases for one service manifest.
func (r *GcloudStepRenderer) Render(m deploy.Manifest, workspaceID, runtimeName string) ([]deploy.CompiledPhase, error) {
	if m.EffectiveWorkloadType() != deploy.WorkloadCloudRun {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedWorkload, m.EffectiveWorkloadType())
	}
	if err := validateIdentifiers(m, runtimeName); err != nil {
		return nil, err
	}

	deployPhase, err := r.deployPhase(m, runtimeName)
	if err != nil {
		return nil, err
	}

	preflight, err := r.preflightPhase(m, workspaceID)
	if err != nil {
		return nil, err
	}
	phases := []deploy.CompiledPhase{
		preflight,
		r.apisPhase(m),
	}
	if p := r.saPhase(m); len(p.Steps) > 0 {
		phases = append(phases, p)
	}
	if p := r.secretsCheckPhase(m); len(p.Steps) > 0 {
		phases = append(phases, p)
	}
	if p := r.infraDepsPhase(m); len(p.Steps) > 0 {
		phases = append(phases, p)
	}
	phases = append(phases, r.buildPushPhase(m), deployPhase, r.verifyPhase(runtimeName))
	return phases, nil
}

// validateIdentifiers fails fast on any manifest identifier outside its strict
// charset — these become command WORDS, so quoting alone is not enough trust.
func validateIdentifiers(m deploy.Manifest, runtimeName string) error {
	if !nameRe.MatchString(runtimeName) {
		return fmt.Errorf("%w: runtime name %q", ErrUnrenderable, runtimeName)
	}
	for _, ev := range m.EnvVars {
		if !envKeyRe.MatchString(ev.Key) {
			return fmt.Errorf("%w: env var key %q", ErrUnrenderable, ev.Key)
		}
		if ev.Secret {
			name, version, ok := splitSecretRef(ev.Value)
			// Version charset is validated too (review Major): "todo o resto"
			// permitiria contrabandear ",OUTRA=ref" invisível ao parity/scan.
			if !ok || !nameRe.MatchString(name) || !secretVersionRe.MatchString(version) {
				return fmt.Errorf("%w: secret reference %q for key %s must be name[:version], where version is a number or latest", ErrUnrenderable, ev.Value, ev.Key)
			}
			continue
		}
		// Literal multiline fica ilegível no runbook persistido (review Minor).
		if strings.ContainsAny(ev.Value, "\n\r") {
			return fmt.Errorf("%w: env var %s contains a newline, and a runbook does not support it", ErrUnrenderable, ev.Key)
		}
	}
	if len(m.ServiceAccounts) > 1 {
		return fmt.Errorf("%w: cloud-run aceita UMA service account de runtime; manifest tem %d — remova as extras", ErrUnrenderable, len(m.ServiceAccounts))
	}
	for _, sa := range m.ServiceAccounts {
		if !saRe.MatchString(sa) {
			return fmt.Errorf("%w: service account %q", ErrUnrenderable, sa)
		}
	}
	for _, b := range m.IAM {
		if !iamMemberRe.MatchString(b.Member) {
			return fmt.Errorf("%w: iam member %q", ErrUnrenderable, b.Member)
		}
		if !iamRoleRe.MatchString(b.Role) {
			return fmt.Errorf("%w: iam role %q", ErrUnrenderable, b.Role)
		}
	}
	for _, s := range m.Subscriptions {
		if !nameRe.MatchString(s) {
			return fmt.Errorf("%w: subscription %q", ErrUnrenderable, s)
		}
	}
	if m.Network.VPC != "" && !nameRe.MatchString(m.Network.VPC) {
		return fmt.Errorf("%w: vpc connector %q", ErrUnrenderable, m.Network.VPC)
	}
	return nil
}

func (r *GcloudStepRenderer) preflightPhase(m deploy.Manifest, workspaceID string) (deploy.CompiledPhase, error) {
	// pipeline_id determinístico (W3): o gate `preflight` do step-0 aterrissa
	// no MESMO pipeline que o run-record alimenta (rb-<runbook_id>).
	pipelineID := "rb-deploy-" + m.Service + "-" + string(m.Env)
	// json.Marshal (não %q): escapes Go ≠ JSON para bytes fora do ASCII.
	payloadBytes, err := json.Marshal(map[string]string{"workspace_id": workspaceID, "service": m.Service, "env": string(m.Env), "pipeline_id": pipelineID})
	if err != nil {
		return deploy.CompiledPhase{}, fmt.Errorf("%w: preflight payload: %v", ErrUnrenderable, err)
	}
	payload := string(payloadBytes)
	cmd := fmt.Sprintf(`ukar-cli tool deploy.preflight --json %s | jq -e '.ok == true' >/dev/null`, shellQuote(payload))
	return deploy.CompiledPhase{Name: deploy.PhasePreflight, Steps: []deploy.CompiledStep{{
		Command:     cmd,
		Description: "Gate: aborta o run se o preflight reprovar (manifest, parity, value-source, cloud)",
		TimeoutSec:  defaultStepTimeout,
	}}}, nil
}

func (r *GcloudStepRenderer) apisPhase(m deploy.Manifest) deploy.CompiledPhase {
	apis := []string{"run.googleapis.com", "artifactregistry.googleapis.com"}
	if hasSecretRefs(m) {
		apis = append(apis, "secretmanager.googleapis.com")
	}
	if len(m.Subscriptions) > 0 {
		apis = append(apis, "pubsub.googleapis.com")
	}
	if len(m.Params) > 0 {
		apis = append(apis, "parametermanager.googleapis.com")
	}
	sort.Strings(apis)
	return deploy.CompiledPhase{Name: deploy.PhaseAPIs, Steps: []deploy.CompiledStep{{
		Command:     fmt.Sprintf("gcloud services enable %s --project={{project}} --quiet", strings.Join(apis, " ")),
		Description: "Habilita as APIs exigidas pelas fases deste runbook (idempotente)",
		TimeoutSec:  defaultStepTimeout,
	}}}
}

// saPhase ensures the runtime service account exists. Service-level IAM
// bindings do NOT live here: `gcloud run services add-iam-policy-binding`
// requires the service to EXIST, so they render inside the deploy phase, after
// the deploy step — otherwise greenfield aborts (review Major).
func (r *GcloudStepRenderer) saPhase(m deploy.Manifest) deploy.CompiledPhase {
	var steps []deploy.CompiledStep
	for _, sa := range m.ServiceAccounts {
		id, ok := saLocalID(sa)
		if !ok {
			continue
		}
		steps = append(steps, deploy.CompiledStep{
			Command: fmt.Sprintf(
				"gcloud iam service-accounts describe %s --project={{project}} >/dev/null 2>&1 || gcloud iam service-accounts create %s --project={{project}} --display-name=%s",
				shellQuote(sa), shellQuote(id), shellQuote(id)),
			Description: fmt.Sprintf("Garante service account %s (describe || create)", sa),
			TimeoutSec:  defaultStepTimeout,
		})
	}
	return deploy.CompiledPhase{Name: deploy.PhaseSAIAM, Steps: steps}
}

func (r *GcloudStepRenderer) secretsCheckPhase(m deploy.Manifest) deploy.CompiledPhase {
	names := map[string]bool{}
	for _, ev := range m.EnvVars {
		if !ev.Secret {
			continue
		}
		if name, _, ok := splitSecretRef(ev.Value); ok {
			names[name] = true
		}
	}
	if len(names) == 0 {
		return deploy.CompiledPhase{Name: deploy.PhaseSecretsCheck}
	}
	ordered := make([]string, 0, len(names))
	for n := range names {
		ordered = append(ordered, shellQuote(n))
	}
	sort.Strings(ordered)
	var b strings.Builder
	b.WriteString("missing=0; for s in ")
	b.WriteString(strings.Join(ordered, " "))
	b.WriteString(`; do gcloud secrets describe "$s" --project={{project}} --format="value(name)" >/dev/null 2>&1 || { echo "MISSING SECRET: $s"; missing=1; }; done; [ "$missing" = "0" ]`)
	return deploy.CompiledPhase{Name: deploy.PhaseSecretsCheck, Steps: []deploy.CompiledStep{{
		Command:     b.String(),
		Description: fmt.Sprintf("Verifica existência dos %d secrets referenciados (nunca valores)", len(ordered)),
		TimeoutSec:  defaultStepTimeout,
	}}}
}

func (r *GcloudStepRenderer) infraDepsPhase(m deploy.Manifest) deploy.CompiledPhase {
	var steps []deploy.CompiledStep
	for _, sub := range m.Subscriptions {
		steps = append(steps, deploy.CompiledStep{
			Command:     fmt.Sprintf("gcloud pubsub subscriptions describe %s --project={{project}} --format=\"value(name)\"", shellQuote(sub)),
			Description: fmt.Sprintf("Verifica subscription %s (criação é do escopo dono — shared-infra)", sub),
			TimeoutSec:  defaultStepTimeout,
		})
	}
	return deploy.CompiledPhase{Name: deploy.PhaseInfraDeps, Steps: steps}
}

func (r *GcloudStepRenderer) buildPushPhase(m deploy.Manifest) deploy.CompiledPhase {
	return deploy.CompiledPhase{Name: deploy.PhaseBuildPush, Steps: []deploy.CompiledStep{{
		Command:     fmt.Sprintf("gcloud artifacts docker images describe %s --project={{project}} >/dev/null", shellQuote(m.Image)),
		Description: "Confirma que a imagem existe no registry antes do deploy",
		TimeoutSec:  defaultStepTimeout,
	}}}
}

// envVarDelimiters are the candidate --set-env-vars delimiters, in order.
// ASCII only; '^' excluded (it frames the ^d^ syntax itself).
var envVarDelimiters = []string{"@", "|", "#", "~", ";", ":", "%", "+"}

// pickDelimiter returns the first candidate absent from every key/value.
func pickDelimiter(pairs []string) (string, error) {
	for _, d := range envVarDelimiters {
		hit := false
		for _, p := range pairs {
			if strings.Contains(p, d) {
				hit = true
				break
			}
		}
		if !hit {
			return d, nil
		}
	}
	return "", fmt.Errorf("%w: no usable delimiter for --set-env-vars, because the values contain every candidate %v", ErrUnrenderable, envVarDelimiters)
}

// deployPhase renders `gcloud run deploy` with EVERY manifest-derived flag,
// then the service-level IAM bindings (which require the service to exist).
func (r *GcloudStepRenderer) deployPhase(m deploy.Manifest, runtimeName string) (deploy.CompiledPhase, error) {
	args := []string{
		fmt.Sprintf("gcloud run deploy %s", runtimeName),
		fmt.Sprintf("--image=%s", shellQuote(m.Image)),
		"--region={{region}}",
		"--project={{project}}",
		"--quiet",
	}

	var literalPairs, secretPairs []string
	for _, ev := range m.EnvVars {
		if ev.Secret {
			name, version, _ := splitSecretRef(ev.Value) // charset validado antes
			secretPairs = append(secretPairs, fmt.Sprintf("%s=%s:%s", ev.Key, name, version))
		} else {
			literalPairs = append(literalPairs, fmt.Sprintf("%s=%s", ev.Key, ev.Value))
		}
	}
	if len(literalPairs) > 0 {
		delim, err := pickDelimiter(literalPairs)
		if err != nil {
			return deploy.CompiledPhase{}, err
		}
		// The WHOLE flag value is one shell-quoted token — quotes/metachars in
		// values cannot escape; gcloud splits on the declared custom delimiter.
		args = append(args, fmt.Sprintf("--set-env-vars=%s", shellQuote(fmt.Sprintf("^%s^%s", delim, strings.Join(literalPairs, delim)))))
	}
	if len(secretPairs) > 0 {
		args = append(args, fmt.Sprintf("--set-secrets=%s", shellQuote(strings.Join(secretPairs, ","))))
	}
	if len(m.ServiceAccounts) == 1 {
		args = append(args, fmt.Sprintf("--service-account=%s", shellQuote(m.ServiceAccounts[0])))
	}
	if m.Network.VPC != "" {
		args = append(args, fmt.Sprintf("--vpc-connector=%s", shellQuote(m.Network.VPC)))
	}
	if m.Network.IngressInternal {
		args = append(args, "--ingress=internal", "--no-allow-unauthenticated")
	}
	if m.Workload.CPU != "" {
		args = append(args, fmt.Sprintf("--cpu=%s", shellQuote(m.Workload.CPU)))
	}
	if m.Workload.Memory != "" {
		args = append(args, fmt.Sprintf("--memory=%s", shellQuote(m.Workload.Memory)))
	}
	if m.Workload.MinInstances > 0 {
		args = append(args, fmt.Sprintf("--min-instances=%d", m.Workload.MinInstances))
	}
	if m.Workload.MaxInstances > 0 {
		args = append(args, fmt.Sprintf("--max-instances=%d", m.Workload.MaxInstances))
	}

	steps := []deploy.CompiledStep{{
		Command:     strings.Join(args, " \\\n  "),
		Description: fmt.Sprintf("Deploy %s (todas as flags derivadas do manifest; secrets só por referência)", runtimeName),
		TimeoutSec:  deployStepTimeout,
		Confirm:     true,
	}}
	// Service-level IAM AFTER the service exists (greenfield-safe).
	for _, b := range m.IAM {
		steps = append(steps, deploy.CompiledStep{
			Command: fmt.Sprintf(
				"gcloud run services add-iam-policy-binding %s --member=%s --role=%s --region={{region}} --project={{project}} --quiet",
				runtimeName, shellQuote(b.Member), shellQuote(b.Role)),
			Description: fmt.Sprintf("IAM: %s → %s (idempotente; requer o serviço já existente)", b.Role, b.Member),
			TimeoutSec:  defaultStepTimeout,
		})
	}
	return deploy.CompiledPhase{Name: deploy.PhaseDeploy, Steps: steps}, nil
}

func (r *GcloudStepRenderer) verifyPhase(runtimeName string) deploy.CompiledPhase {
	cmd := fmt.Sprintf(
		`test "$(gcloud run services describe %s --region={{region}} --project={{project}} --format='value(status.conditions[0].status)')" = "True"`,
		runtimeName)
	return deploy.CompiledPhase{Name: deploy.PhaseVerify, Steps: []deploy.CompiledStep{{
		Command:     cmd,
		Description: "Smoke: revisão Ready=True após o deploy",
		TimeoutSec:  defaultStepTimeout,
	}}}
}

func hasSecretRefs(m deploy.Manifest) bool {
	for _, ev := range m.EnvVars {
		if ev.Secret {
			return true
		}
	}
	return false
}

// splitSecretRef parses "name:version" secret references (version optional → latest).
func splitSecretRef(v string) (name, version string, ok bool) {
	if v == "" {
		return "", "", false
	}
	if i := strings.IndexByte(v, ':'); i > 0 {
		if i == len(v)-1 {
			return v[:i], "latest", true
		}
		return v[:i], v[i+1:], true
	}
	return v, "latest", true
}

func saLocalID(email string) (string, bool) {
	i := strings.IndexByte(email, '@')
	if i <= 0 {
		return "", false
	}
	return email[:i], true
}
