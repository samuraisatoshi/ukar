package pty

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
	"github.com/creack/pty"
)

var envAllowlist = map[string]struct{}{
	"PATH": {}, "HOME": {}, "USER": {}, "SHELL": {}, "LANG": {},
	"LC_ALL": {}, "TMPDIR": {}, "TERM": {}, "XDG_RUNTIME_DIR": {},
}

var promptRe = regexp.MustCompile(`(?i)\[y/n\]|\(yes/no\)|continue\?|proceed\?|are you sure`)

// WorkspacePtyRunner executes commands in a real PTY (master/slave) using creack/pty.
type WorkspacePtyRunner struct{}

var _ domainpty.PtyRunnerPort = (*WorkspacePtyRunner)(nil)

func NewWorkspacePtyRunner() *WorkspacePtyRunner {
	return &WorkspacePtyRunner{}
}

func (r *WorkspacePtyRunner) Run(
	ctx context.Context,
	input *domainpty.WorkspaceBashInput,
	publish domainpty.BrokerPublishFn,
) (*domainpty.PtySessionResult, error) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}

	var cmd *exec.Cmd
	if input.Mode == domainpty.ModeClaudeCode {
		prompt := ""
		if input.Prompt != nil {
			prompt = *input.Prompt
		}
		cmd = exec.CommandContext(ctx, "claude", "--print", prompt)
	} else {
		command := ""
		if input.Command != nil {
			command = *input.Command
		}
		cmd = exec.CommandContext(ctx, shell, "-c", command)
	}

	cmd.Env = buildSafeEnv(input)
	if input.Workdir != nil {
		cmd.Dir = *input.Workdir
	}

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 50, Cols: 120})
	if err != nil {
		return nil, fmt.Errorf("pty.Start: %w", err)
	}
	defer ptmx.Close()

	// cmd.Wait() runs decoupled from the ptmx read loop below. If the command
	// backgrounds a subprocess that inherits the pty slave (&, nohup, starting
	// a server) without redirecting its stdio away, the immediate process can
	// exit while ptmx.Read still blocks — because the slave stays open via the
	// backgrounded child. Waiting on the read loop to finish before calling
	// Wait() left the already-exited process unreaped (a zombie) for as long
	// as the background child kept the pty open, sometimes indefinitely.
	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()

	// Create output log file.
	agentID := "default"
	if input.AgentID != nil {
		agentID = *input.AgentID
	}
	logFile, err := os.CreateTemp("", fmt.Sprintf("ukar-pty-%s-*.log", sanitizeID(agentID)))
	if err != nil {
		return nil, fmt.Errorf("pty: create log file: %w", err)
	}
	logPath := logFile.Name()
	defer logFile.Close()

	timeoutMs := input.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = 300_000
	}
	timer := time.AfterFunc(time.Duration(timeoutMs)*time.Millisecond, func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		time.AfterFunc(5*time.Second, func() {
			_ = cmd.Process.Kill()
		})
	})
	defer timer.Stop()

	const excerptMax = 2000

	hash := sha256.New()
	var excerptBuf strings.Builder
	var lineCount int
	var sizeBytes int64
	channel := "pty-" + agentID
	startedAt := time.Now()

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 4096)
		for {
			n, readErr := ptmx.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				hash.Write(chunk)
				_, _ = logFile.Write(chunk)
				sizeBytes += int64(n)
				lineCount += bytes.Count(chunk, []byte("\n"))

				// Rolling excerpt for diagnostic on non-zero exit.
				combined := excerptBuf.String() + string(chunk)
				if len(combined) > excerptMax {
					combined = combined[len(combined)-excerptMax:]
				}
				excerptBuf.Reset()
				excerptBuf.WriteString(combined)

				if input.StreamToBroker && publish != nil {
					publish(channel, sanitize(string(chunk)))
				}
				if input.AutoConfirm && promptRe.MatchString(string(chunk)) {
					_, _ = io.WriteString(ptmx, "yes\n")
				}
			}
			if readErr != nil {
				return
			}
		}
	}()

	select {
	case <-readDone:
		// Normal case: EOF once every holder of the pty slave closed it.
		<-waitDone
	case <-waitDone:
		// The invoked process exited but the slave is still held open by a
		// backgrounded child. Force-close the master to unblock the pending
		// Read (Close on *os.File interrupts a concurrent blocked Read in Go,
		// the same mechanism net.Conn relies on for cancellation) instead of
		// waiting on a process we no longer care about.
		_ = ptmx.Close()
		<-readDone
	}

	durationMs := time.Since(startedAt).Milliseconds()
	outputSha256 := hex.EncodeToString(hash.Sum(nil))

	exitCode := 0
	if cmd.ProcessState != nil {
		exitCode = cmd.ProcessState.ExitCode()
	}

	result := &domainpty.PtySessionResult{
		ExitCode:     exitCode,
		OutputSha256: outputSha256,
		DurationMs:   durationMs,
		FilePath:     logPath,
		Lines:        lineCount,
		SizeBytes:    sizeBytes,
	}
	if exitCode != 0 {
		s := excerptBuf.String()
		result.DiagnosticExcerpt = &s
	}
	return result, nil
}

// sanitizeID strips characters unsafe for filenames, keeping alphanumerics and hyphens.
func sanitizeID(id string) string {
	var sb strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			sb.WriteRune(r)
		} else {
			sb.WriteRune('-')
		}
	}
	return sb.String()
}

func buildSafeEnv(input *domainpty.WorkspaceBashInput) []string {
	safe := make([]string, 0, len(envAllowlist)+4)
	for _, kv := range os.Environ() {
		k := kv[:strings.IndexByte(kv, '=')]
		if _, ok := envAllowlist[k]; ok {
			safe = append(safe, kv)
		}
	}
	filtered := make([]string, 0, len(safe)+3)
	for _, kv := range safe {
		if !strings.HasPrefix(kv, "TERM=") {
			filtered = append(filtered, kv)
		}
	}
	filtered = append(filtered, "TERM=xterm-256color")

	if input.ProjectID != nil {
		filtered = append(filtered, "GOOGLE_CLOUD_PROJECT="+*input.ProjectID)
	}
	if input.ConfigName != nil {
		filtered = append(filtered, "CLOUDSDK_ACTIVE_CONFIG_NAME="+*input.ConfigName)
	}
	return filtered
}

var secretRe = regexp.MustCompile(`(?i)(Bearer\s+|--key-file[= ]|Authorization:\s*)\S+`)

func sanitize(s string) string {
	return secretRe.ReplaceAllStringFunc(s, func(m string) string {
		idx := strings.IndexAny(m, " =:")
		if idx < 0 {
			return m
		}
		return m[:idx+1] + "[REDACTED]"
	})
}
