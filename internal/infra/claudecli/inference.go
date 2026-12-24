// Package claudecli implements inference.LocalInference via the claude-code CLI
// in headless mode (-p --output-format json). CD-622, CD-643.
//
// This deliberately does NOT pass --bare: on this CLI version --bare fails to
// resolve the terminal's stored credentials ("Not logged in · Please run
// /login") even when a plain `claude -p` in the same environment authenticates
// fine — confirmed live, isolated to the --bare flag itself (independent of
// --output-format, env, or sandboxing). CD-CLAUDECLI-DROP-BARE-FLAG. The
// startup cost without --bare (~15s vs ~1s) is the accepted trade for
// authentication actually working.
package claudecli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// Available reports whether the claude CLI binary is on PATH.
func Available() bool {
	_, err := exec.LookPath("claude")
	return err == nil
}

// ClaudeCLIInference implements inference.LocalInference by shelling out to
// `claude -p "<prompt>" --output-format json`. The binary must be on PATH;
// call Available() before constructing to confirm. Credentials are inherited
// from the environment (Vertex AI ADC, Bedrock, the CLI's own stored login,
// etc.) — no API key is read or required by this package.
type ClaudeCLIInference struct{}

// New returns a ClaudeCLIInference. Panics if the claude binary is not on PATH.
func New() *ClaudeCLIInference {
	if !Available() {
		panic("claudecli: claude binary not found on PATH")
	}
	return &ClaudeCLIInference{}
}

// claudeJSONResp is the --output-format json envelope.
type claudeJSONResp struct {
	Result  string `json:"result"`
	IsError bool   `json:"is_error"`
}

// Complete implements inference.LocalInference. It invokes
// `claude -p <prompt> --output-format json` and extracts the result field
// from the JSON response. See the package doc comment for why --bare is not
// used despite the latency cost.
func (c *ClaudeCLIInference) Complete(ctx context.Context, req inference.CompletionRequest) (string, error) {
	if req.Prompt == "" {
		return "", inference.ErrEmptyInput
	}

	args := []string{"-p", req.Prompt, "--output-format", "json"}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.System != "" {
		args = append(args, "--append-system-prompt", req.System)
	}

	cmd := exec.CommandContext(ctx, "claude", args...)
	// Strip ANTHROPIC_API_KEY so the CLI falls back to Vertex AI ADC or other
	// provider credentials configured in the environment. An invalid key would
	// cause auth failures in bare mode. CD-622.
	cmd.Env = filterEnv(os.Environ(), "ANTHROPIC_API_KEY")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()

	// Parse stdout JSON first — the CLI always writes JSON to stdout even on
	// auth/API errors (is_error=true, non-zero exit). Extracting the result
	// field gives a human-readable message instead of "exit status 1". CD-652.
	var resp claudeJSONResp
	if jsonErr := json.Unmarshal(stdout.Bytes(), &resp); jsonErr == nil {
		result := strings.TrimSpace(resp.Result)
		if resp.IsError || runErr != nil {
			if result != "" {
				return "", fmt.Errorf("claude-cli: %s", result)
			}
		} else if result != "" {
			return result, nil
		}
	}

	if runErr != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = runErr.Error()
		}
		return "", fmt.Errorf("claude-cli: %s", detail)
	}

	// Fallback: treat raw stdout as plain text (pre-json versions).
	out := strings.TrimSpace(stdout.String())
	if out == "" {
		return "", fmt.Errorf("claude-cli: empty response")
	}
	return out, nil
}


// filterEnv returns a copy of env with all entries whose key matches any of
// the provided keys removed.
func filterEnv(env []string, excludeKeys ...string) []string {
	result := make([]string, 0, len(env))
	for _, e := range env {
		exclude := false
		for _, k := range excludeKeys {
			if strings.HasPrefix(e, k+"=") {
				exclude = true
				break
			}
		}
		if !exclude {
			result = append(result, e)
		}
	}
	return result
}
