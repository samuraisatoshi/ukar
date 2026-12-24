package terraform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// Compile-time assertion: TerraformInspector must satisfy iac.Inspector.
var _ iac.Inspector = (*TerraformInspector)(nil)

// runner is the injectable seam for executing external commands. It mirrors
// exec.CommandContext(...).Output but also embeds stderr in the returned error
// so callers can classify failures (credential, permission, …) without a
// separate channel. The bytes returned are stdout on success.
type runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// lookPath is the injectable seam for resolving binary paths, mirroring
// exec.LookPath. Returning an error means the binary is absent from PATH.
type lookPath func(string) (string, error)

// Config holds the configuration for TerraformInspector.
type Config struct {
	// WorkDir is the terraform working directory passed via the -chdir flag.
	// An empty string omits the flag (terraform uses the process working dir).
	WorkDir string

	// Binary is the name or absolute path of the terraform executable.
	// Defaults to "terraform" when empty.
	Binary string
}

// TerraformInspector implements iac.Inspector by shelling out to the terraform
// binary and parsing the JSON output of `terraform show -json`.
type TerraformInspector struct {
	cfg  Config
	run  runner
	look lookPath
}

// NewTerraformInspector returns a TerraformInspector wired to the real
// exec.CommandContext and exec.LookPath seams. Binary defaults to "terraform"
// when cfg.Binary is empty.
func NewTerraformInspector(cfg Config) *TerraformInspector {
	if cfg.Binary == "" {
		cfg.Binary = "terraform"
	}
	return &TerraformInspector{
		cfg:  cfg,
		run:  defaultRunner,
		look: exec.LookPath,
	}
}

// newTestInspector is an unexported constructor used by unit tests to inject
// fake runner and lookPath seams without a real terraform binary.
func newTestInspector(cfg Config, r runner, l lookPath) *TerraformInspector {
	if cfg.Binary == "" {
		cfg.Binary = "terraform"
	}
	return &TerraformInspector{cfg: cfg, run: r, look: l}
}

// defaultRunner executes name with the given args via exec.CommandContext.
// When the command exits with a non-zero status, the returned error message
// includes the captured stderr so that the caller can classify the failure
// (credential, permission, …) without needing a separate stderr channel.
// No credential value is read or echoed here — that sanitisation is the
// caller's responsibility.
func defaultRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
			return nil, fmt.Errorf("%w; stderr: %s", err, string(exitErr.Stderr))
		}
	}
	return out, err
}

// stderrMarker separates the exec status from the embedded terraform stderr in
// a runner error (see defaultRunner). It is the seam used to strip stderr.
const stderrMarker = "; stderr: "

// sanitizeRunnerError returns a forwardable message for a non-credential runner
// failure with the embedded terraform stderr removed. The runner appends the
// stderr after stderrMarker; everything from that marker on is dropped so the
// stderr (which may echo resource attributes or variable values) never crosses
// the boundary. Errors without the marker are returned verbatim (they carry
// only the exec status).
func sanitizeRunnerError(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, stderrMarker); i >= 0 {
		return msg[:i]
	}
	return msg
}

// Observe runs `terraform [-chdir=WorkDir] show -json`, parses the state, and
// returns an iac.IaCDomain reflecting the live infrastructure.
//
// Fail-fast rules enforced in order:
//  1. Binary not on PATH → error wrapping iac.ErrInspectorUnavailable.
//  2. Command fails with a credential/permission error → generic error wrapping
//     iac.ErrInspectorUnavailable (raw stderr is NEVER forwarded).
//  3. State is null/empty (never applied) → iac.ErrNotFound.
func (t *TerraformInspector) Observe(ctx context.Context, domain string) (iac.IaCDomain, error) {
	// 1. Binary availability — fail-fast before any network call.
	if _, err := t.look(t.cfg.Binary); err != nil {
		return iac.IaCDomain{}, fmt.Errorf(
			"%w: terraform binary not found on PATH", iac.ErrInspectorUnavailable,
		)
	}

	// 2. Build the argument list.
	args := make([]string, 0, 3)
	if t.cfg.WorkDir != "" {
		args = append(args, "-chdir="+t.cfg.WorkDir)
	}
	args = append(args, "show", "-json")

	// 3. Execute terraform show -json.
	out, err := t.run(ctx, t.cfg.Binary, args...)
	if err != nil {
		if isCredentialError(err) {
			// Wrap with a generic message — never echo the raw error which may
			// contain tokens, service-account keys, or other credentials.
			return iac.IaCDomain{}, fmt.Errorf(
				"%w: cloud credentials unavailable or insufficient permissions",
				iac.ErrInspectorUnavailable,
			)
		}
		// Non-credential failure (syntax, plan, provider). The runner embeds the
		// raw terraform stderr in the error, which can still echo resource
		// attributes or variable values — strip it before forwarding (defence in
		// depth). Use %s over the sanitised string (NOT %w over err) so the
		// stderr cannot be recovered by walking the error chain. This stays a
		// generic error (not ErrInspectorUnavailable) to preserve classification.
		return iac.IaCDomain{}, fmt.Errorf("terraform show failed: %s", sanitizeRunnerError(err))
	}

	// 4. Parse the state JSON.
	resources, err := parseStateResources(out)
	if err != nil {
		return iac.IaCDomain{}, fmt.Errorf("parsing terraform state: %w", err)
	}
	if resources == nil {
		// Null or structurally absent state: domain has never been applied.
		return iac.IaCDomain{}, iac.ErrNotFound
	}

	return iac.IaCDomain{
		Name:      domain,
		Status:    iac.DomainStatusApplied,
		Resources: resources,
	}, nil
}

// isCredentialError reports whether err looks like a cloud credential or
// permission failure. We match a conservative set of keywords used by
// Terraform and common cloud providers. This is intentionally string-based
// rather than typed so it works regardless of which cloud provider's error
// wrapping is in play.
func isCredentialError(err error) bool {
	lower := strings.ToLower(err.Error())
	for _, kw := range []string{
		"unauthorized",
		"unauthenticated",
		"no credentials",
		"no valid credential",
		"invalid credentials",
		"credential",
		"permission denied",
		"access denied",
		"forbidden",
		"authentication failed",
		"authentication",
	} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// JSON shapes for terraform show -json output
// ---------------------------------------------------------------------------

// tfState is the top-level shape of `terraform show -json`.
type tfState struct {
	Values *tfValues `json:"values"`
}

// tfValues holds the root module values tree.
type tfValues struct {
	RootModule *tfRootModule `json:"root_module"`
}

// tfRootModule contains the flat resource list for the root module.
type tfRootModule struct {
	Resources []tfResource `json:"resources"`
}

// tfResource is one entry in the resources array.
type tfResource struct {
	// Type is the provider resource type (e.g. "google_cloud_run_service").
	Type string `json:"type"`
	// Name is the local resource name defined in the .tf file.
	Name string `json:"name"`
	// Values holds the resource's attributes as returned by the provider.
	// Only string-valued entries are mapped to iac.Resource.Attrs.
	Values map[string]interface{} `json:"values"`
}

// parseStateResources unmarshals a terraform show -json blob and returns the
// resources as []iac.Resource. Only string-valued attributes are included in
// Attrs; numeric, boolean, and nested values are silently dropped.
//
// Returns (nil, nil) when the state is null or contains no values section —
// the caller interprets nil as "domain not yet applied" (iac.ErrNotFound).
func parseStateResources(data []byte) ([]iac.Resource, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil // empty/whitespace stdout — domain never applied
	}
	var state tfState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, err
	}
	if state.Values == nil || state.Values.RootModule == nil {
		return nil, nil // null / empty state — domain never applied
	}

	raw := state.Values.RootModule.Resources
	resources := make([]iac.Resource, 0, len(raw))
	for _, r := range raw {
		attrs := make(map[string]string, len(r.Values))
		for k, v := range r.Values {
			if s, ok := v.(string); ok {
				attrs[k] = s
			}
		}
		resources = append(resources, iac.Resource{
			Kind:  iac.ResourceKind(r.Type),
			Name:  r.Name,
			Attrs: attrs,
		})
	}
	return resources, nil
}
