package installer

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// scriptRule answers any command whose "name args..." text contains `contains`; uses > 0 limits how often it fires.
type scriptRule struct {
	contains string
	out      string
	err      error
	uses     int
	used     int
}

// scriptRunner is a Runner that records every call and answers from ordered rules (default: success, no output).
type scriptRunner struct {
	available map[string]bool
	rules     []*scriptRule
	runs      [][]string
	onRun     func(name string, args []string)
}

func newScript(available ...string) *scriptRunner {
	s := &scriptRunner{available: map[string]bool{}}
	for _, a := range available {
		s.available[a] = true
	}
	return s
}

func (s *scriptRunner) on(contains, out string, err error, uses ...int) *scriptRunner {
	rule := &scriptRule{contains: contains, out: out, err: err}
	if len(uses) > 0 {
		rule.uses = uses[0]
	}
	s.rules = append(s.rules, rule)
	return s
}

func (s *scriptRunner) LookPath(name string) bool { return s.available[name] }

func (s *scriptRunner) Run(name string, args ...string) (string, error) {
	s.runs = append(s.runs, append([]string{name}, args...))
	if s.onRun != nil {
		s.onRun(name, args)
	}
	joined := name + " " + strings.Join(args, " ")
	for _, rule := range s.rules {
		if !strings.Contains(joined, rule.contains) || (rule.uses > 0 && rule.used >= rule.uses) {
			continue
		}
		rule.used++
		return rule.out, rule.err
	}
	return "", nil
}

// index is the position of the first recorded call containing sub, or -1.
func (s *scriptRunner) index(sub string) int {
	for i, run := range s.runs {
		if strings.Contains(strings.Join(run, " "), sub) {
			return i
		}
	}
	return -1
}

func (s *scriptRunner) count(sub string) int {
	n := 0
	for _, run := range s.runs {
		if strings.Contains(strings.Join(run, " "), sub) {
			n++
		}
	}
	return n
}

// exitCodeErr is a Runner error that carries a process exit code, like *exec.ExitError.
type exitCodeErr int

func (e exitCodeErr) Error() string { return fmt.Sprintf("exit status %d", int(e)) }
func (e exitCodeErr) ExitCode() int { return int(e) }

// withBrewPrefix stubs brewPrefix for the test (restored via t.Cleanup).
func withBrewPrefix(t *testing.T, fn func(formula string) (string, error)) {
	t.Helper()
	prev := brewPrefix
	brewPrefix = fn
	t.Cleanup(func() { brewPrefix = prev })
}

// withFastReadiness bounds the readiness wait and counts the pauses instead of sleeping.
func withFastReadiness(t *testing.T, attempts int) *int {
	t.Helper()
	prevAttempts, prevPause := pgReadyAttempts, pgReadyPause
	pauses := 0
	pgReadyAttempts = attempts
	pgReadyPause = func() { pauses++ }
	t.Cleanup(func() { pgReadyAttempts, pgReadyPause = prevAttempts, prevPause })
	return &pauses
}

// kegWithPsql makes a fake Homebrew prefix whose bin/psql exists; returns the prefix.
func kegWithPsql(t *testing.T) string {
	t.Helper()
	prefix := t.TempDir()
	bin := filepath.Join(prefix, "bin")
	if err := os.MkdirAll(bin, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFileHelper(t, filepath.Join(bin, "psql"), "")
	return prefix
}
