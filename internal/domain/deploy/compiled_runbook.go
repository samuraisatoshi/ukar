package deploy

import (
	"fmt"
	"regexp"
	"strings"
)

// compiled_runbook.go — CD-DEPLOY-RUNBOOK-COMPILER (EP-DEPLOYMENT-RUNBOOKS W1).
// CompiledRunbook is the deterministic output of compiling a Manifest (plus
// ibom deps and resolved config) into an executable deployment runbook. It is
// a pure value: no I/O, no wall-clock, no LLM — the same inputs always produce
// the same runbook. Greenfield and brownfield share ONE runbook: every step is
// idempotent by construction (describe → create-if-missing → update), except
// the params-seed phase, which is create-only by invariant (factory defaults
// are never updated after the first deploy — overrides live outside deploy).

// RunbookPhase names one canonical phase of a deployment runbook.
type RunbookPhase string

// Canonical phases, in execution order. The compiler must emit phases in this
// order; the aggregate rejects any other ordering.
const (
	// PhasePreflight aborts the run when deploy.preflight reports ok=false
	// (gate enforcement lives in the runbook itself — works for human runs).
	PhasePreflight RunbookPhase = "preflight"
	// PhaseAPIs enables the GCP services the scope requires (union across the
	// scope's manifests — hoisted, once per project/env in composite runs).
	PhaseAPIs RunbookPhase = "apis"
	// PhaseSharedInfra creates platform-owned shared resources (topics,
	// buckets, queues). Owner-scope only; service-scope runs never create them.
	PhaseSharedInfra RunbookPhase = "shared-infra"
	// PhaseParamsSeed seeds factory-default parameters (Parameter Manager).
	// CREATE-ONLY: renderers must never emit an update for this phase — the
	// immutability rule is construction, not convention.
	PhaseParamsSeed RunbookPhase = "params-seed"
	// PhaseSAIAM creates the service account and applies IAM bindings.
	PhaseSAIAM RunbookPhase = "sa-iam"
	// PhaseSecretsCheck verifies every referenced secret exists (check, not
	// seed — secret VALUES never travel through the runbook).
	PhaseSecretsCheck RunbookPhase = "secrets-check"
	// PhaseInfraDeps applies per-consumer bindings (subscriptions, queue
	// consumers) owned by the service being deployed.
	PhaseInfraDeps RunbookPhase = "infra-deps"
	// PhaseBuildPush builds and pushes the container image.
	PhaseBuildPush RunbookPhase = "build-push"
	// PhaseDeploy deploys the service with every flag derived from the manifest.
	PhaseDeploy RunbookPhase = "deploy"
	// PhaseVerify smoke-checks the deployed revision.
	PhaseVerify RunbookPhase = "verify"
)

// phaseOrder maps each canonical phase to its position. Also the membership set.
var phaseOrder = map[RunbookPhase]int{
	PhasePreflight:    0,
	PhaseAPIs:         1,
	PhaseSharedInfra:  2,
	PhaseParamsSeed:   3,
	PhaseSAIAM:        4,
	PhaseSecretsCheck: 5,
	PhaseInfraDeps:    6,
	PhaseBuildPush:    7,
	PhaseDeploy:       8,
	PhaseVerify:       9,
}

// CompiledStep is one executable command inside a phase. Commands are
// parameterised with {{project}}/{{region}}/{{tag}} placeholders resolved by
// the runbook engine at execution time — never hardcoded per environment.
type CompiledStep struct {
	Command     string
	Description string
	TimeoutSec  int
	// Confirm pauses for human confirmation before the step runs (used for
	// steps whose blast radius warrants an explicit go).
	Confirm bool
}

// CompiledPhase groups the steps of one canonical phase.
type CompiledPhase struct {
	Name  RunbookPhase
	Steps []CompiledStep
}

// CompiledRunbook is the aggregate root: the full, ordered, validated
// deployment runbook for one (service, env). RuntimeName is the resolved
// physical service name (runtime_prefix + service, or the manifest override).
type CompiledRunbook struct {
	Service     string
	Env         Env
	RuntimeName string
	Phases      []CompiledPhase
}

// RunbookID returns the deterministic runbook id for a (service, env).
func RunbookID(service string, env Env) string {
	return fmt.Sprintf("deploy-%s-%s", service, env)
}

// ID returns this runbook's deterministic id.
func (c CompiledRunbook) ID() string { return RunbookID(c.Service, c.Env) }

// NewCompiledRunbook constructs a validated CompiledRunbook with defensive
// copies. Invariants enforced here (violations are errors, never warnings):
//   - service non-empty, env valid, runtimeName non-empty;
//   - at least one phase; every phase canonical; phases strictly in canonical
//     order (no duplicates, no reordering);
//   - every phase has ≥1 step; every step has a non-empty command and a
//     positive timeout;
//   - no step carries credential-looking plaintext (see looksLikeCredential;
//     high-confidence patterns only — secret REFERENCES like name:latest and
//     service-account emails are legitimate and must pass).
func NewCompiledRunbook(service string, env Env, runtimeName string, phases []CompiledPhase) (CompiledRunbook, error) {
	if strings.TrimSpace(service) == "" {
		return CompiledRunbook{}, ErrEmptyService
	}
	if !env.Valid() {
		return CompiledRunbook{}, ErrInvalidEnv
	}
	if strings.TrimSpace(runtimeName) == "" {
		return CompiledRunbook{}, fmt.Errorf("%w: runtime name must not be empty (resolve runtime_prefix/runtime_name first)", ErrCompiledRunbookInvalid)
	}
	if len(phases) == 0 {
		return CompiledRunbook{}, fmt.Errorf("%w: at least one phase is required", ErrCompiledRunbookInvalid)
	}

	copied := make([]CompiledPhase, len(phases))
	prev := -1
	for i, p := range phases {
		pos, known := phaseOrder[p.Name]
		if !known {
			return CompiledRunbook{}, fmt.Errorf("%w: phase[%d] %q is not canonical", ErrCompiledRunbookInvalid, i, p.Name)
		}
		if pos <= prev {
			return CompiledRunbook{}, fmt.Errorf("%w: phase[%d] %q out of canonical order", ErrCompiledRunbookInvalid, i, p.Name)
		}
		prev = pos

		if len(p.Steps) == 0 {
			return CompiledRunbook{}, fmt.Errorf("%w: phase %q has no steps", ErrCompiledRunbookInvalid, p.Name)
		}
		steps := make([]CompiledStep, len(p.Steps))
		for j, s := range p.Steps {
			if strings.TrimSpace(s.Command) == "" {
				return CompiledRunbook{}, fmt.Errorf("%w: phase %q step[%d] has an empty command", ErrCompiledRunbookInvalid, p.Name, j)
			}
			if s.TimeoutSec <= 0 {
				return CompiledRunbook{}, fmt.Errorf("%w: phase %q step[%d] must have a positive timeout", ErrCompiledRunbookInvalid, p.Name, j)
			}
			if looksLikeCredential(s.Command) {
				return CompiledRunbook{}, fmt.Errorf("%w: phase %q step[%d] carries credential-looking plaintext — use a secret reference", ErrCompiledRunbookInvalid, p.Name, j)
			}
			steps[j] = s
		}
		copied[i] = CompiledPhase{Name: p.Name, Steps: steps}
	}

	return CompiledRunbook{Service: service, Env: env, RuntimeName: runtimeName, Phases: copied}, nil
}

// ResolveRuntimeName maps a logical service name to its physical runtime name:
// the manifest override wins; otherwise the orchestrator's runtime_prefix is
// applied. Pure — the single place the logical→physical rule exists.
func ResolveRuntimeName(m Manifest, runtimePrefix string) string {
	if m.RuntimeName != "" {
		return m.RuntimeName
	}
	return runtimePrefix + m.Service
}

// credentialPatterns are HIGH-CONFIDENCE credential shapes. Deliberately
// narrower than runbook.MaskSecrets (a PII log-masker): commands legitimately
// contain service-account EMAILS and secret REFERENCES (name:latest), which
// must pass. What must never pass: an actual token/key/password literal.
// Review finding: the "opaque literal after sensitive word" heuristic is
// structurally defeated inside joined command lines, so it applies ONLY to
// isolated values (LooksLikeSecretValue) — command-level checks keep the
// prefix patterns, which are position-independent.
var credentialPatterns = []*regexp.Regexp{
	regexp.MustCompile(`eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`), // JWT
	regexp.MustCompile(`-----BEGIN [A-Z ]+PRIVATE KEY-----`),                            // PEM
	regexp.MustCompile(`AIza[0-9A-Za-z_\-]{35}`),                                        // Google API key
	regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{16,}`),                                      // sk-style API keys (OpenAI/Anthropic)
	regexp.MustCompile(`\bya29\.[A-Za-z0-9_\-]{20,}`),                                   // Google OAuth token
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{16,}`),                                  // GitHub tokens
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),                                          // AWS access key id
	regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}`),                                // Slack tokens
}

// looksLikeCredential reports whether s contains credential-looking plaintext.
// Position-independent prefixes only — safe over full command lines.
func looksLikeCredential(s string) bool {
	for _, re := range credentialPatterns {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

// sensitiveTokens are the credential words that, as the LAST underscore-token
// of an env var key, demand Secret=true (DB_PASSWORD, SMTP_PASS, JWT_SECRET,
// API_KEY, ACCESS_TOKEN, REDIS_AUTH, MYSQL_PWD, or bare PASSWORD/SECRET/...).
// Terminal-token matching (not suffix regex) avoids both the FN class
// (DB_PASS, MYSQL_PWD) and the FP class (TOKEN_TTL, KEY_NAME) — review finding.
var sensitiveTokens = map[string]bool{
	"PASS": true, "PASSWD": true, "PASSWORD": true, "PWD": true,
	"SECRET": true, "TOKEN": true, "KEY": true, "APIKEY": true,
	"CREDENTIAL": true, "CREDENTIALS": true, "AUTH": true,
	"HMAC": true, "SIGNING": true, "SIGNATURE": true, "SALT": true,
	"PAT": true, "SK": true, "DSN": true,
}

// sensitiveKeyExceptions are well-known NON-credential keys that end in a
// sensitive token: file paths, public material and partition/idempotency keys.
var sensitiveKeyExceptions = map[string]bool{
	"GOOGLE_APPLICATION_CREDENTIALS": true, // path to a file, not the credential
	"PUBLIC_KEY":                     true,
	"PARTITION_KEY":                  true,
	"IDEMPOTENCY_KEY":                true,
	"KMS_KEY":                        true, // resource NAME of a KMS key
	"SSH_AUTH":                       true,
}

// urlCredentialRe: URL userinfo carrying a password — user part may be empty
// (redis://:pass@host), review Minor.
var urlCredentialRe = regexp.MustCompile(`://[^/\s@'"]*:[^/\s@'"]+@`)

// opaqueValueRe: long opaque literal on an ISOLATED value. '/' excluded so
// resource paths (projects/x/topics/y) never match; the extra class-mixture
// requirement below keeps long kebab-case flag values out (review Major).
var opaqueValueRe = regexp.MustCompile(`^[A-Za-z0-9+_=-]{32,}$`)

// IsSensitiveEnvKey reports whether key names a credential by convention.
// Rule: the LAST underscore-token is a credential word, and the key is not a
// documented exception (nor PUBLIC_*-prefixed material).
func IsSensitiveEnvKey(key string) bool {
	upper := strings.ToUpper(key)
	if sensitiveKeyExceptions[upper] || strings.HasPrefix(upper, "PUBLIC_") {
		return false
	}
	toks := strings.Split(upper, "_")
	return sensitiveTokens[toks[len(toks)-1]]
}

// LooksLikeSecretValue inspects ONE isolated value for credential shapes:
// high-confidence prefixes, URL userinfo passwords, and long opaque literals
// (which must mix upper+lower+digit — base64-ish — to avoid flagging long
// lowercase identifiers).
func LooksLikeSecretValue(value string) bool {
	if looksLikeCredential(value) {
		return true
	}
	if urlCredentialRe.MatchString(value) {
		return true
	}
	if !opaqueValueRe.MatchString(value) {
		return false
	}
	var hasUpper, hasLower, hasDigit bool
	for _, r := range value {
		switch {
		case r >= 'A' && r <= 'Z':
			hasUpper = true
		case r >= 'a' && r <= 'z':
			hasLower = true
		case r >= '0' && r <= '9':
			hasDigit = true
		}
	}
	return hasUpper && hasLower && hasDigit
}

// hexBlobRe: long pure-hex string. NOT part of LooksLikeSecretValue for
// literal VALUES (collides with commit SHAs and image digests) — used only
// where a hex blob is near-certainly wrong, e.g. as a secret reference NAME.
var hexBlobRe = regexp.MustCompile(`^[0-9a-fA-F]{32,}$`)

// IsHexBlob reports whether s is a long pure-hex string.
func IsHexBlob(s string) bool { return hexBlobRe.MatchString(s) }

// boolishValues are values that prove a sensitive-named key is a toggle.
var boolishValues = map[string]bool{
	"true": true, "false": true, "yes": true, "no": true, "on": true, "off": true,
	"0": true, "1": true, "enabled": true, "disabled": true,
}

var integerValueRe = regexp.MustCompile(`^-?[0-9]+$`)

// IsProvablyNonCredentialValue reports whether value cannot plausibly be a
// credential: booleans/toggles, pure integers, absolute paths and GCP resource
// paths (review Major: REQUIRE_AUTH=true, SKIP_AUTH=0, OBJECT_KEY=/path must
// not need a waiver). Everything else under a sensitive key needs Secret=true
// or the explicit PlaintextOK waiver.
func IsProvablyNonCredentialValue(value string) bool {
	if boolishValues[strings.ToLower(value)] || integerValueRe.MatchString(value) {
		return true
	}
	return strings.HasPrefix(value, "/") || strings.HasPrefix(value, "projects/") || strings.HasPrefix(value, "gs://")
}
