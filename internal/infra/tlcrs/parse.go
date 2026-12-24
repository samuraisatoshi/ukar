package tlcrs

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/formalspec"
)

const (
	parseTimeout = 15 * time.Second
	maxSpecBytes = 1 << 20
	maxDiagLines = 30
	maxDiagWidth = 300
)

var moduleRe = regexp.MustCompile(`(?m)^-{4,}\s*MODULE\s+([A-Za-z0-9_]+)\s*-{4,}`)

// Parse runs the tlc-rs parse check on a spec text. The text goes to a private temp folder.
func (r *Runner) Parse(ctx context.Context, spec string) (formalspec.ParseResult, error) {
	bin, err := r.locate()
	if err != nil {
		return formalspec.ParseResult{}, err
	}
	res := formalspec.ParseResult{Engine: bin.Info, Class: formalspec.ClassSpecError}
	if len(spec) > maxSpecBytes {
		return res, fmt.Errorf("spec has %d bytes: the limit is %d", len(spec), maxSpecBytes)
	}
	match := moduleRe.FindStringSubmatch(spec)
	if match == nil {
		res.Errors = []string{"the spec has no module header: start it with ---- MODULE name ----"}
		return res, nil
	}
	dir, err := os.MkdirTemp("", "ukar-sany-")
	if err != nil {
		return res, fmt.Errorf("make temp folder: %w", err)
	}
	defer os.RemoveAll(dir)
	file := match[1] + ".tla"
	if err := os.WriteFile(filepath.Join(dir, file), []byte(spec), 0o600); err != nil {
		return res, fmt.Errorf("write spec file: %w", err)
	}

	runCtx, cancel := context.WithTimeout(ctx, parseTimeout)
	defer cancel()
	out := newTail(outputCap)
	cmd := exec.CommandContext(runCtx, bin.Path, "--tlcrs-sany", file) //nolint:gosec // argv list, no shell
	cmd.Dir, cmd.Env = dir, cleanEnv()
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = waitDelay
	runErr := cmd.Run()

	if ctxErr := runCtx.Err(); ctxErr != nil {
		return res, fmt.Errorf("tlc-rs parse check stopped: %w", ctxErr)
	}
	code, err := exitCode(runErr)
	if err != nil {
		return res, err
	}
	res.ExitCode, res.Class, res.Valid = code, formalspec.ClassifyExit(code), code == 0
	if !res.Valid {
		res.Errors = failureLines(res, out.String())
	}
	return res, nil
}

// failureLines gives the lines that explain a failed parse check. An engine failure names its class first.
func failureLines(res formalspec.ParseResult, output string) []string {
	lines := diagnostics(output)
	if res.Class != formalspec.ClassSpecError {
		lines = append([]string{fmt.Sprintf("tlc-rs %s (exit %d)", res.Class, res.ExitCode)}, lines...)
	}
	if len(lines) == 0 {
		lines = []string{fmt.Sprintf("tlc-rs %s (exit %d) with no message", res.Class, res.ExitCode)}
	}
	return lines
}

// diagnostics keeps the message lines of the output. The output is untrusted data: it is text only.
func diagnostics(output string) []string {
	var lines []string
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "Parsing file") || strings.HasPrefix(line, "Semantic processing of module") {
			continue
		}
		if len(line) > maxDiagWidth {
			line = line[:maxDiagWidth]
		}
		lines = append(lines, strings.ToValidUTF8(line, "�"))
		if len(lines) == maxDiagLines {
			break
		}
	}
	return lines
}
