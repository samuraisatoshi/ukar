package gcp

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// cloud_preflight.go — CD-DEPLOY-PREFLIGHT-CLOUD W2-01. GcloudPreflight
// implements deploy.CloudPreflight via the read-only gcloud CLI, following the
// GcpInfraVerifier pattern. The command runner is injectable so unit tests
// exercise every status path without a real gcloud.

var _ deploy.CloudPreflight = (*GcloudPreflight)(nil)

// DriftFunc runs the read-only single-service audit for drift detection
// (wired from the reverse-engineer reader in the composition root; nil =
// check unavailable).
type DriftFunc func(ctx context.Context, project, service string, env deploy.Env) (drift []string, err error)

// GcloudPreflight runs real checks against a GCP project.
type GcloudPreflight struct {
	run   func(ctx context.Context, args ...string) (string, error)
	drift DriftFunc
}

// NewGcloudPreflight constructs the adapter. drift may be nil (CheckDrift
// reports fail with guidance — explicit, never silent).
func NewGcloudPreflight(drift DriftFunc) *GcloudPreflight {
	return &GcloudPreflight{run: runGcloud, drift: drift}
}

func runGcloud(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "gcloud", args...).CombinedOutput()
	return string(out), err
}

// authFail recognises credential problems and returns the actionable fail.
func authFail(name, out string) (deploy.CloudCheck, bool) {
	m := strings.ToLower(out)
	if strings.Contains(m, "reauthentication") || strings.Contains(m, "not authenticated") ||
		strings.Contains(m, "gcloud auth login") || strings.Contains(m, "could not find default credentials") {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail,
			Detail: "credencial gcloud ausente/expirada — rode: gcloud auth login"}, true
	}
	return deploy.CloudCheck{}, false
}

// resourceNotFound classifies gcloud stderr as "this resource does not exist"
// per resource kind — a per-kind predicate, NOT the reader's service-scoped
// isNotFoundMsg (review Major: one predicate must not arbitrate 4 kinds).
func resourceNotFound(kind, out, id string) bool {
	m := strings.ToLower(out)
	notFound := strings.Contains(m, "not_found") || strings.Contains(m, "not found") ||
		strings.Contains(m, "could not be found") || strings.Contains(m, "does not exist")
	if kind == "service-account" {
		// gcloud may not echo the email ("NOT_FOUND: Unknown service account") —
		// the describe targeted exactly this email, so NOT_FOUND alone is
		// unambiguous here (review Major: greenfield must not block on SA).
		return notFound || strings.Contains(m, "unknown service account")
	}
	// secret/image: require the id in the message so a project-level or
	// permission failure is never misread as "resource absent".
	return notFound && id != "" && strings.Contains(m, strings.ToLower(id))
}

// Manifest-derived values are untrusted input. gcloud runs without a shell,
// so the risk is argument injection (a value starting with "-" is parsed as a
// flag and silently changes the invocation). Reject shapes before shell-out.
var (
	secretNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	imageRefRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9./:@_-]*$`)
	saEmailRe    = regexp.MustCompile(`^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+$`)
)

// CheckAPIs lists enabled services once and diffs. Missing = will-create.
func (g *GcloudPreflight) CheckAPIs(ctx context.Context, project string, apis []string) deploy.CloudCheck {
	const name = "cloud-apis"
	if len(apis) == 0 {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckOK, Detail: "nenhuma API exigida"}
	}
	out, err := g.run(ctx, "services", "list", "--enabled", "--project="+project, "--format=value(config.name)")
	if err != nil {
		if c, isAuth := authFail(name, out); isAuth {
			return c
		}
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail, Detail: trim(out)}
	}
	enabled := map[string]bool{}
	for _, l := range strings.Split(out, "\n") {
		enabled[strings.TrimSpace(l)] = true
	}
	var missing []string
	for _, a := range apis {
		if !enabled[a] {
			missing = append(missing, a)
		}
	}
	if len(missing) == 0 {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckOK}
	}
	sort.Strings(missing)
	return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckWillCreate,
		Detail: "APIs a habilitar (fase apis do runbook): " + strings.Join(missing, ", ")}
}

// CheckSecrets lists the project's secret NAMES once and diffs (review Major:
// one gcloud spawn, not N sequential describes in a blocking-gate path).
// Missing = FAIL (valores são human-provisioned — secrets-seed/pass), nunca
// will-create.
func (g *GcloudPreflight) CheckSecrets(ctx context.Context, project string, names []string) deploy.CloudCheck {
	const name = "cloud-secrets"
	if len(names) == 0 {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckOK, Detail: "nenhum secret referenciado"}
	}
	for _, s := range names {
		if !secretNameRe.MatchString(s) {
			return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail,
				Detail: fmt.Sprintf("nome de secret inválido no manifest (charset [A-Za-z0-9_-]): %q", s)}
		}
	}
	out, err := g.run(ctx, "secrets", "list", "--project="+project, "--format=value(name)")
	if err != nil {
		if c, isAuth := authFail(name, out); isAuth {
			return c
		}
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail, Detail: trim(out)}
	}
	existing := map[string]bool{}
	for _, l := range strings.Split(out, "\n") {
		n := strings.TrimSpace(l)
		// gcloud pode listar o resource name completo (projects/N/secrets/X).
		if i := strings.LastIndexByte(n, '/'); i >= 0 {
			n = n[i+1:]
		}
		existing[n] = true
	}
	var missing []string
	for _, s := range names {
		if !existing[s] {
			missing = append(missing, s)
		}
	}
	if len(missing) == 0 {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckOK}
	}
	sort.Strings(missing)
	return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail,
		Detail: "secrets ausentes no project (seed é humano — runbook secrets-seed/pass vault): " + strings.Join(missing, ", ")}
}

// CheckServiceAccount: missing SA = will-create (fase sa-iam cria).
func (g *GcloudPreflight) CheckServiceAccount(ctx context.Context, project, email string) deploy.CloudCheck {
	const name = "cloud-service-account"
	if email == "" {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckOK, Detail: "manifest sem SA dedicada (usa a default)"}
	}
	if !saEmailRe.MatchString(email) {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail,
			Detail: fmt.Sprintf("service account inválida no manifest: %q", email)}
	}
	out, err := g.run(ctx, "iam", "service-accounts", "describe", email, "--project="+project, "--format=value(email)")
	if err == nil {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckOK}
	}
	if c, isAuth := authFail(name, out); isAuth {
		return c
	}
	if resourceNotFound("service-account", out, email) {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckWillCreate,
			Detail: "SA ausente — fase sa-iam do runbook cria: " + email}
	}
	return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail, Detail: trim(out)}
}

// CheckImage: missing image = FAIL (build/push é externo ao runbook).
func (g *GcloudPreflight) CheckImage(ctx context.Context, project, image string) deploy.CloudCheck {
	const name = "cloud-image"
	if image == "" {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail, Detail: "manifest sem image — materialize o baseline ou defina a imagem"}
	}
	if !imageRefRe.MatchString(image) {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail,
			Detail: fmt.Sprintf("referência de imagem inválida no manifest: %q", image)}
	}
	out, err := g.run(ctx, "artifacts", "docker", "images", "describe", image, "--project="+project)
	if err == nil {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckOK}
	}
	if c, isAuth := authFail(name, out); isAuth {
		return c
	}
	if resourceNotFound("image", out, image) {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail,
			Detail: "imagem não existe no registry — rode o build/push antes do deploy: " + image}
	}
	return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail, Detail: trim(out)}
}

// paramRefRe validates a ParamRef.Reference (Parameter Manager resource path)
// before shelling out — same injection-guard rationale as secretNameRe/imageRefRe.
var paramRefRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9/_-]*$`)

// CheckParams lists the project's Parameter Manager resource names once and
// diffs (same one-spawn pattern as CheckSecrets). Missing = FAIL: the
// resource is human/governance-provisioned via iac_param-seed, never created
// by the deployment runbook.
func (g *GcloudPreflight) CheckParams(ctx context.Context, project string, refs []deploy.ParamRef) deploy.CloudCheck {
	const name = "cloud-params"
	if len(refs) == 0 {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckOK, Detail: "nenhum param referenciado"}
	}
	for _, p := range refs {
		if !paramRefRe.MatchString(p.Reference) {
			return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail,
				Detail: fmt.Sprintf("reference de param inválida no manifest (charset [A-Za-z0-9/_-]): %q", p.Reference)}
		}
	}
	out, err := g.run(ctx, "parametermanager", "parameters", "list", "--project="+project, "--location=global", "--format=value(name)")
	if err != nil {
		if c, isAuth := authFail(name, out); isAuth {
			return c
		}
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail, Detail: trim(out)}
	}
	// gcloud --format=value(name) on parametermanager returns the FULL resource
	// path (projects/.../locations/global/parameters/X); a manifest Reference
	// may be either the full path or just the short name. Normalise BOTH sides
	// to the short name before comparing — normalising only one side (as
	// CheckSecrets does, where secretNames() already extracts short names) is
	// wrong here because neither side's format is guaranteed.
	//
	// Trade-off (known, accepted): leaf-only matching means a Reference is
	// considered present if ANY parameter with that short name exists in the
	// checked project/location — it does not verify Reference's own
	// project/location segments (if present) actually match. This is a
	// pragmatic choice given ParamRef.Reference has no canonical-form contract
	// (see CD-DEPLOY-MANIFEST-PARAM-REF); tightening it would require defining
	// that contract first, which is out of this card's scope.
	shortName := func(s string) string {
		if i := strings.LastIndexByte(s, '/'); i >= 0 {
			return s[i+1:]
		}
		return s
	}
	existing := map[string]bool{}
	for _, l := range strings.Split(out, "\n") {
		existing[shortName(strings.TrimSpace(l))] = true
	}
	var missing []string
	for _, p := range refs {
		if !existing[shortName(strings.TrimSpace(p.Reference))] {
			missing = append(missing, p.Reference)
		}
	}
	if len(missing) == 0 {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckOK}
	}
	sort.Strings(missing)
	return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail,
		Detail: "params ausentes no Parameter Manager (seed é humano — iac_param-seed): " + strings.Join(missing, ", ")}
}

// CheckDrift runs the injected read-only single-service audit. Informative:
// drift is reported in the detail, the check stays ok (the drift GATE lives
// in promotion). Unavailable audit = fail, explicit.
func (g *GcloudPreflight) CheckDrift(ctx context.Context, project, service string, env deploy.Env) deploy.CloudCheck {
	const name = "cloud-drift"
	if g.drift == nil {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail, Detail: "auditoria de drift indisponível — verifique o provider cloud do core"}
	}
	drift, err := g.drift(ctx, project, service, env)
	if err != nil {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckFail, Detail: err.Error()}
	}
	if len(drift) == 0 {
		return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckOK}
	}
	return deploy.CloudCheck{Name: name, Status: deploy.CloudCheckOK,
		Detail: fmt.Sprintf("drift informativo (%d): %s", len(drift), strings.Join(drift, "; "))}
}

// trim truncates on a rune boundary (review Minor: byte-slicing could split a
// multi-byte rune and emit invalid UTF-8 into the JSON response).
func trim(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 200 {
		return s
	}
	cut := 200
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
