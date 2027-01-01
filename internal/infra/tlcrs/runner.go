package tlcrs

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/formalspec"
)

const (
	outputCap     = 64 * 1024
	maxOutputFlag = "256MiB"
	maxMemoryFlag = "8GiB"
	timeLimitMark = "stopped: the time limit of"
	waitDelay     = 5 * time.Second
	// DefaultGrace is the time that tlc-rs gets to stop itself before the kill.
	DefaultGrace = 10 * time.Second
)

// Runner is the ModelChecker engine that runs the tlc-rs binary.
type Runner struct {
	locate func() (Binary, error)
	// Grace is added to the request timeout. The engine stops itself first.
	Grace time.Duration
}

var _ formalspec.ModelChecker = (*Runner)(nil)

// NewRunner builds a Runner. env is the value of EnvBin.
func NewRunner(env string) *Runner {
	return &Runner{
		locate: func() (Binary, error) { return Locate(env, exec.LookPath, MinVersion) },
		Grace:  DefaultGrace,
	}
}

// Engine locates the binary and checks its version.
func (r *Runner) Engine() (formalspec.EngineInfo, error) {
	bin, err := r.locate()
	return bin.Info, err
}

// Check runs tlc-rs in the folder of the spec. It never opens a shell.
func (r *Runner) Check(ctx context.Context, req formalspec.CheckRequest) (formalspec.CheckResult, error) {
	bin, err := r.locate()
	if err != nil {
		return formalspec.CheckResult{}, err
	}
	if !filepath.IsAbs(req.SpecPath) {
		return formalspec.CheckResult{}, fmt.Errorf("spec path must be absolute: %q", req.SpecPath)
	}
	metadir, err := os.MkdirTemp("", "ukar-tlcrs-")
	if err != nil {
		return formalspec.CheckResult{}, fmt.Errorf("make metadir: %w", err)
	}
	defer os.RemoveAll(metadir)

	runCtx, cancel := context.WithTimeout(ctx, req.Timeout+r.Grace)
	defer cancel()
	out := newTail(outputCap)
	cmd := exec.CommandContext(runCtx, bin.Path, buildArgs(req, metadir)...) //nolint:gosec // argv list, no shell
	cmd.Dir = filepath.Dir(req.SpecPath)
	cmd.Env = cleanEnv()
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = waitDelay

	start := time.Now()
	runErr := cmd.Run()
	res := formalspec.CheckResult{Engine: bin.Info, Output: out.String(), Duration: time.Since(start)}
	return classify(runCtx, runErr, out, res)
}

// exitCode reads the exit code from a Run error. A start failure or a signal is an error.
func exitCode(runErr error) (int, error) {
	if runErr == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if !errors.As(runErr, &exitErr) {
		return 0, fmt.Errorf("run tlc-rs: %w", runErr)
	}
	if exitErr.ExitCode() < 0 {
		return exitErr.ExitCode(), fmt.Errorf("tlc-rs ended by a signal: %w", runErr)
	}
	return exitErr.ExitCode(), nil
}

func classify(runCtx context.Context, runErr error, out *tail, res formalspec.CheckResult) (formalspec.CheckResult, error) {
	if ctxErr := runCtx.Err(); ctxErr != nil {
		res.Class, res.ExitCode = formalspec.ClassLimit, -1
		res.TimedOut = errors.Is(ctxErr, context.DeadlineExceeded)
		return res, fmt.Errorf("tlc-rs stopped by the caller after %s: %w", res.Duration.Round(time.Millisecond), ctxErr)
	}
	code, err := exitCode(runErr)
	res.ExitCode = code
	if err != nil {
		res.Class = formalspec.ClassOther
		return res, err
	}
	res.Class = formalspec.ClassifyExit(res.ExitCode)
	res.Valid = res.ExitCode == 0 && out.Success()
	res.TimedOut = res.Class == formalspec.ClassLimit && strings.Contains(res.Output, timeLimitMark)
	return res, nil
}

func buildArgs(req formalspec.CheckRequest, metadir string) []string {
	args := []string{
		"-metadir", metadir,
		"--tlcrs-max-time", maxTimeArg(req.Timeout),
		"--tlcrs-max-output", maxOutputFlag,
		"--tlcrs-max-memory", maxMemoryFlag,
	}
	if req.AuditStrict {
		args = append(args, "--tlcrs-audit-strict")
	}
	if req.CheckVacuityStrict {
		args = append(args, "--tlcrs-check-vacuity=strict")
	}
	if req.TraceJSONPath != "" {
		args = append(args, "--tlcrs-trace-json", req.TraceJSONPath)
	}
	if req.ConfigPath != "" {
		args = append(args, "-config", req.ConfigPath)
	}
	return append(args, filepath.Base(req.SpecPath))
}

func maxTimeArg(d time.Duration) string {
	secs := int(math.Ceil(d.Seconds()))
	if secs < 1 {
		secs = 1
	}
	return fmt.Sprintf("%ds", secs)
}
