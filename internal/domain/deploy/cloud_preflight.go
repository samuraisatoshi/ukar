package deploy

import "context"

// cloud_preflight.go — CD-DEPLOY-PREFLIGHT-CLOUD (EP-DEPLOYMENT-RUNBOOKS W2).
// CloudPreflight is the port for REAL checks against the target cloud project
// of an env — the data-only preflight (manifest/parity/value-source) gains
// eyes on the world. Read-only by contract: implementations NEVER mutate.
//
// Status semantics (greenfield is first-class):
//   - ok: the resource exists / no drift;
//   - will-create: absent, but the deployment runbook CREATES it (APIs, SA)
//     — informative, never blocks;
//   - fail: absent and the runbook does NOT create it (image, secret VALUES,
//     project itself), or the check could not run (credential expired) — the
//     Detail always carries the exact remediation command.

// CloudCheckStatus is the outcome of one cloud preflight check.
type CloudCheckStatus string

const (
	CloudCheckOK         CloudCheckStatus = "ok"
	CloudCheckWillCreate CloudCheckStatus = "will-create"
	CloudCheckFail       CloudCheckStatus = "fail"
)

// CloudCheck is one named check result. Operational failures are expressed as
// Status=fail with an actionable Detail — never a silent skip.
type CloudCheck struct {
	Name   string           `json:"name"`
	Status CloudCheckStatus `json:"status"`
	Detail string           `json:"detail,omitempty"`
}

// Blocks reports whether this check must block the deploy gate.
func (c CloudCheck) Blocks() bool { return c.Status == CloudCheckFail }

// CloudPreflight runs the real-world checks for one (service, env) against
// the env's cloud project. ISP: exactly what deploy.preflight consumes.
type CloudPreflight interface {
	// CheckAPIs verifies the given service APIs are enabled in the project.
	// Missing APIs are will-create (the runbook's `apis` phase enables them).
	CheckAPIs(ctx context.Context, project string, apis []string) CloudCheck
	// CheckSecrets verifies every referenced secret NAME exists. A missing
	// secret is FAIL: values are human-provisioned (secrets-seed/pass vault),
	// never created by the deployment runbook.
	CheckSecrets(ctx context.Context, project string, names []string) CloudCheck
	// CheckServiceAccount verifies the runtime SA exists. Missing = will-create.
	CheckServiceAccount(ctx context.Context, project, email string) CloudCheck
	// CheckImage verifies the container image exists in the registry. Missing =
	// FAIL: building/pushing is outside the deployment runbook.
	CheckImage(ctx context.Context, project, image string) CloudCheck
	// CheckDrift compares the desired manifest vs the live state of the TARGET
	// service only (read-only audit — never the apply-style reconciler). Drift
	// found = ok with detail (informative here; the drift GATE lives in
	// promotion); audit unavailable or target unreadable = fail.
	CheckDrift(ctx context.Context, project, service string, env Env) CloudCheck
	// CheckParams verifies every referenced Parameter Manager resource exists
	// (see ParamRef, CD-DEPLOY-MANIFEST-PARAM-REF). A missing resource is FAIL:
	// like secret values, the resource is human/governance-provisioned via
	// iac_param-seed — never created by the deployment runbook.
	CheckParams(ctx context.Context, project string, refs []ParamRef) CloudCheck
}
