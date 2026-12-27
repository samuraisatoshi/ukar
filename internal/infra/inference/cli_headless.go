package inference

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// CLIHeadlessInference runs any configured headless CLI (Claude, AGY, Codex, etc.)
// directly without a shell, sending system+prompt on stdin and returning stdout.
type CLIHeadlessInference struct {
	providerName string
	command      string
	args         []string
	modelFlag    string
	model        string
	timeout      time.Duration
}

var _ domaininference.LocalInference = (*CLIHeadlessInference)(nil)

// NewCLIHeadlessInference builds a generic headless CLI inference adapter.
func NewCLIHeadlessInference(providerName string, prov domaininference.ProviderConfig, model string) *CLIHeadlessInference {
	timeout := 120 * time.Second
	if prov.TimeoutSec > 0 {
		timeout = time.Duration(prov.TimeoutSec) * time.Second
	}
	return &CLIHeadlessInference{
		providerName: providerName,
		command:      strings.TrimSpace(prov.Command),
		args:         append([]string(nil), prov.Args...),
		modelFlag:    strings.TrimSpace(prov.ModelFlag),
		model:        strings.TrimSpace(model),
		timeout:      timeout,
	}
}

func (c *CLIHeadlessInference) Complete(ctx context.Context, req domaininference.CompletionRequest) (string, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return "", domaininference.ErrEmptyInput
	}
	if c.command == "" {
		return "", fmt.Errorf("%w: cli_headless provider %q missing command", domaininference.ErrNotConfigured, c.providerName)
	}
	binPath, err := exec.LookPath(c.command)
	if err != nil {
		return "", fmt.Errorf("%w: provider %q command %q not found on PATH", domaininference.ErrNotConfigured, c.providerName, c.command)
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = c.model
	}
	argv := append([]string(nil), c.args...)
	if c.modelFlag != "" && model != "" {
		argv = append(argv, c.modelFlag, model)
	}

	var stdinBuf bytes.Buffer
	if sys := strings.TrimSpace(req.System); sys != "" {
		stdinBuf.WriteString(sys)
		stdinBuf.WriteString("\n\n")
	}
	stdinBuf.WriteString(req.Prompt)

	runCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, binPath, argv...) //nolint:gosec // direct argv, no shell
	cmd.Stdin = &stdinBuf
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("provider %q (%s) failed: %w: %s", c.providerName, c.command, err, strings.TrimSpace(stderr.String()))
	}
	out := strings.TrimSpace(stdout.String())
	if out == "" {
		return "", fmt.Errorf("provider %q (%s) returned empty output", c.providerName, c.command)
	}
	return out, nil
}
