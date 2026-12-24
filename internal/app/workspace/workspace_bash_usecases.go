package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
	domainws "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

var secretMaskRe = regexp.MustCompile(`(?i)(Bearer\s+|--key-file[= ]|Authorization:\s*)\S+`)

const analyzeThresholdBytes = 8192
const analyzeCapBytes = 4096

// WorkspaceBashUseCases orchestrates PTY execution with cloud project resolution and audit logging.
type WorkspaceBashUseCases struct {
	runner    domainpty.PtyRunnerPort
	wsRepo    domainws.WorkspaceRepository
	publish   domainpty.BrokerPublishFn
	inference inference.LocalInference // nullable — nil when OLLAMA_URL is absent
	observer  OpObserver               // nullable — nil disables runbook op capture
	sem       chan struct{}            // bounds concurrent fire-and-forget observations
}

// NewWorkspaceBashUseCases constructs the use case. inf may be nil when Ollama is unavailable;
// analyze=true requests will return a note instead of calling the model.
func NewWorkspaceBashUseCases(
	runner domainpty.PtyRunnerPort,
	wsRepo domainws.WorkspaceRepository,
	publish domainpty.BrokerPublishFn,
	inf inference.LocalInference,
) *WorkspaceBashUseCases {
	return &WorkspaceBashUseCases{runner: runner, wsRepo: wsRepo, publish: publish, inference: inf, sem: make(chan struct{}, observeConcurrency)}
}

// Execute validates input, resolves cloud context, applies path guard, runs PTY, and audits.
func (uc *WorkspaceBashUseCases) Execute(
	ctx context.Context,
	workspaceID *string,
	input *domainpty.WorkspaceBashInput,
) (*domainpty.PtySessionResult, error) {
	if err := uc.validate(input); err != nil {
		return nil, err
	}

	var projectID, configName *string
	if workspaceID != nil && input.Env != nil && uc.wsRepo != nil {
		ws, wsErr := uc.wsRepo.FindByID(ctx, *workspaceID)
		if wsErr != nil {
			// Log and continue: cloud-project resolution is best-effort; bash
			// execution proceeds without a bound GCP project.
			slog.Error("workspace bash: resolve workspace failed", "workspace_id", *workspaceID, "err", wsErr)
		} else {
			for _, cp := range ws.CloudProjects {
				if cp.Env == *input.Env {
					id := cp.ID
					projectID = &id
					configName = &id
					break
				}
			}
		}
	}
	input.ProjectID = projectID
	input.ConfigName = configName

	if input.Workdir != nil {
		resolved := filepath.Clean(*input.Workdir)
		fi, err := os.Stat(resolved)
		if err != nil || !fi.IsDir() {
			return nil, fmt.Errorf("workdir does not exist or is not a directory: %s", resolved)
		}
		input.Workdir = &resolved
	}

	result, err := uc.runner.Run(ctx, input, uc.publish)
	if err != nil {
		return nil, err
	}

	if input.Analyze {
		uc.applyAnalysis(ctx, result)
	}

	uc.audit(workspaceID, input, projectID, result)
	uc.maybeObserve(workspaceID, input, result)
	return result, nil
}

// applyAnalysis performs opt-in llama3.2 summarisation of the output file.
// For output > 8 KB, sets Truncated with a descriptive note (no Ollama call).
// For output <= 8 KB, reads up to 4 KB and calls llama3.2.
func (uc *WorkspaceBashUseCases) applyAnalysis(ctx context.Context, result *domainpty.PtySessionResult) {
	if result.SizeBytes > analyzeThresholdBytes {
		note := fmt.Sprintf("[análise indisponível: saída > 8 KB (%d linhas, %d bytes)]", result.Lines, result.SizeBytes)
		result.Truncated = &note
		return
	}
	if uc.inference == nil {
		note := "[análise indisponível: OLLAMA_URL não configurado]"
		result.Analysis = &note
		return
	}
	f, err := os.Open(result.FilePath)
	if err != nil {
		note := fmt.Sprintf("[análise indisponível: %v]", err)
		result.Analysis = &note
		return
	}
	defer f.Close()

	content := make([]byte, analyzeCapBytes)
	n, _ := f.Read(content)
	if n == 0 {
		return
	}

	text, err := uc.inference.Complete(ctx, inference.CompletionRequest{
		System:    "Analyze this command output. Summarize the key result, any errors, and what happened. Be concise (under 100 words).",
		Prompt:    string(content[:n]),
		MaxTokens: 256,
	})
	if err != nil {
		note := fmt.Sprintf("[análise falhou: %v]", err)
		result.Analysis = &note
		return
	}
	result.Analysis = &text
}

func (uc *WorkspaceBashUseCases) validate(input *domainpty.WorkspaceBashInput) error {
	mode := input.Mode
	if mode == "" {
		mode = domainpty.ModeShell
		input.Mode = mode
	}
	switch mode {
	case domainpty.ModeShell:
		if input.Command == nil || strings.TrimSpace(*input.Command) == "" {
			return fmt.Errorf("command is required when mode=shell")
		}
	case domainpty.ModeClaudeCode:
		if input.Prompt == nil || strings.TrimSpace(*input.Prompt) == "" {
			return fmt.Errorf("prompt is required when mode=claude-code")
		}
	default:
		return fmt.Errorf("invalid mode %q: must be shell or claude-code", mode)
	}
	if input.TimeoutMs <= 0 {
		input.TimeoutMs = 300_000
	}
	return nil
}

func (uc *WorkspaceBashUseCases) audit(
	workspaceID *string,
	input *domainpty.WorkspaceBashInput,
	projectID *string,
	result *domainpty.PtySessionResult,
) {
	// Never log the raw command: ukar-core's stderr is a single stream shared by
	// every session/workspace, and a command can carry secrets no redaction regex
	// reliably catches (a token in a URL, an inline KEY=value, a positional
	// credential). Log a non-reversible reference instead — program verb + sha256
	// + length — enough to correlate/audit without exposing content. For non-shell
	// (claude-code) mode, log only a marker, never the prompt. (CD-SEC-BASH-CMD-LOG-REDACT)
	cmdText := ""
	if input.Mode == domainpty.ModeShell && input.Command != nil {
		cmdText = *input.Command
	}
	verb := ""
	if input.Mode != domainpty.ModeShell {
		verb = "[" + string(input.Mode) + "]"
	} else if fields := strings.Fields(cmdText); len(fields) > 0 {
		verb = fields[0]
	}
	cmdSha := sha256.Sum256([]byte(cmdText))

	wsID := ""
	if workspaceID != nil {
		wsID = *workspaceID
	}
	envLabel := ""
	if input.Env != nil {
		envLabel = *input.Env
	}
	projID := ""
	if projectID != nil {
		projID = *projectID
	}

	entry := map[string]any{
		"timestamp":     time.Now().UTC().Format(time.RFC3339),
		"workspace":     wsID,
		"env":           envLabel,
		"projectId":     projID,
		"mode":          string(input.Mode),
		"commandVerb":   verb,
		"commandSha256": hex.EncodeToString(cmdSha[:]),
		"commandLen":    len(cmdText),
		"exitCode":      result.ExitCode,
		"outputSha256":  result.OutputSha256,
		"filePath":      result.FilePath,
		"sizeBytes":     result.SizeBytes,
	}
	b, _ := json.Marshal(entry)
	_, _ = fmt.Fprintf(os.Stderr, "%s\n", b)
}

const observeConcurrency = 4
const observeTimeout = 30 * time.Second

// OpObserver is the narrow port the bash use case calls after a successful shell
// execution to feed the runbookforge detector. Satisfied structurally by
// runbookforgeapp.CandidateDetectionService.Observe. Optional (nil-safe): when
// unset, Execute behaves exactly as before.
type OpObserver interface {
	Observe(ctx context.Context, workspaceID, occurrenceID, rawCommand string)
}

// SetOpObserver wires the (optional) runbook op observer. nil disables capture.
func (uc *WorkspaceBashUseCases) SetOpObserver(o OpObserver) { uc.observer = o }

// maybeObserve feeds a successful shell execution to the op observer off the hot
// path: a bounded, fire-and-forget goroutine with a detached, time-bounded
// context so detection (which may call a cloud LLM) never adds latency to, or
// fails, the command that triggered it. Under burst load the observation is
// dropped rather than queued — capture is best-effort by design.
func (uc *WorkspaceBashUseCases) maybeObserve(workspaceID *string, input *domainpty.WorkspaceBashInput, result *domainpty.PtySessionResult) {
	if uc.observer == nil || uc.sem == nil || result == nil {
		return
	}
	if input.Mode != domainpty.ModeShell || input.Command == nil || result.ExitCode != 0 {
		return
	}
	if workspaceID == nil || *workspaceID == "" {
		return
	}
	select {
	case uc.sem <- struct{}{}:
	default:
		return // at capacity: drop (best-effort)
	}
	go func(ws, occurrenceID, cmd string) {
		defer func() { <-uc.sem }()
		defer func() {
			if r := recover(); r != nil {
				slog.Error("workspace bash: op observer panicked", "recover", r)
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), observeTimeout)
		defer cancel()
		uc.observer.Observe(ctx, ws, occurrenceID, cmd)
	}(*workspaceID, result.FilePath, *input.Command)
}
