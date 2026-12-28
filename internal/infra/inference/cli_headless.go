package inference

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// CLIHeadlessInference runs any configured headless CLI (Claude, AGY, Grok, OpenCode, etc.)
// directly without a shell, supporting both stdin and final-argument prompt modes.
type CLIHeadlessInference struct {
	providerName string
	command      string
	args         []string
	modelFlag    string
	systemFlag   string
	promptMode   string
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
	mode := strings.ToLower(strings.TrimSpace(prov.PromptMode))
	if mode == "" {
		mode = "stdin"
	}
	return &CLIHeadlessInference{
		providerName: providerName,
		command:      strings.TrimSpace(prov.Command),
		args:         append([]string(nil), prov.Args...),
		modelFlag:    strings.TrimSpace(prov.ModelFlag),
		systemFlag:   strings.TrimSpace(prov.SystemFlag),
		promptMode:   mode,
		model:        strings.TrimSpace(model),
		timeout:      timeout,
	}
}

// resolveCLIBinary searches PATH and standard macOS/Linux user bin directories
// so LaunchAgent/systemd daemons with minimal PATH still locate installed CLIs.
func resolveCLIBinary(name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", os.ErrNotExist
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join("/opt/homebrew/bin", name),
		filepath.Join("/usr/local/bin", name),
	}
	if home != "" {
		candidates = append(candidates, filepath.Join(home, ".local", "bin", name))
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return c, nil
		}
	}
	return "", os.ErrNotExist
}

func (c *CLIHeadlessInference) Complete(ctx context.Context, req domaininference.CompletionRequest) (string, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return "", domaininference.ErrEmptyInput
	}
	if c.command == "" {
		return "", fmt.Errorf("%w: cli_headless provider %q missing command", domaininference.ErrNotConfigured, c.providerName)
	}
	binPath, err := resolveCLIBinary(c.command)
	if err != nil {
		return "", fmt.Errorf("%w: provider %q command %q not found on PATH", domaininference.ErrNotConfigured, c.providerName, c.command)
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = c.model
	}
	argv := append([]string(nil), c.args...)
	if c.modelFlag != "" && model != "" && !strings.EqualFold(model, "default") {
		argv = append(argv, c.modelFlag, model)
	}
	sys := strings.TrimSpace(req.System)
	if c.systemFlag != "" && sys != "" {
		argv = append(argv, c.systemFlag, sys)
	}

	var stdinBuf bytes.Buffer
	if c.promptMode == "arg" {
		prompt := req.Prompt
		if sys != "" && c.systemFlag == "" {
			prompt = sys + "\n\n" + prompt
		}
		argv = append(argv, prompt)
	} else {
		if sys != "" && c.systemFlag == "" {
			stdinBuf.WriteString(sys)
			stdinBuf.WriteString("\n\n")
		}
		stdinBuf.WriteString(req.Prompt)
	}

	runCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, binPath, argv...) //nolint:gosec // direct argv, no shell
	if c.promptMode != "arg" {
		cmd.Stdin = &stdinBuf
	}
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

