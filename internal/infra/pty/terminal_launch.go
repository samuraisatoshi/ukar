package pty

import (
	"os"
	"path/filepath"
	"strings"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
)

const (
	defaultTermRows uint16 = 24
	defaultTermCols uint16 = 80
	minTermRows     uint16 = 2
	minTermCols     uint16 = 10
	maxTermRows     uint16 = 500
	maxTermCols     uint16 = 1000
)

// clampTerminalSize applies the default to a zero size and keeps the rest inside sane bounds, so a request can
// never ask the kernel for a degenerate or enormous window.
func clampTerminalSize(rows, cols uint16) (uint16, uint16) {
	if rows == 0 {
		rows = defaultTermRows
	}
	if cols == 0 {
		cols = defaultTermCols
	}
	return clampU16(rows, minTermRows, maxTermRows), clampU16(cols, minTermCols, maxTermCols)
}

func clampU16(v, lo, hi uint16) uint16 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// validateTerminalDir accepts only an existing absolute directory.
func validateTerminalDir(dir string) error {
	if dir == "" || !filepath.IsAbs(dir) {
		return domainpty.ErrTerminalDir
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return domainpty.ErrTerminalDir
	}
	return nil
}

// allowedLoginShells are the shells a terminal may be launched through, by file name.
var allowedLoginShells = map[string]struct{}{"zsh": {}, "bash": {}, "sh": {}}

// terminalShell picks the login shell: the user's $SHELL when it is an executable absolute path to a known shell,
// otherwise the first known shell found. The value of $SHELL is never executed as a command line.
func terminalShell() string {
	if sh := os.Getenv("SHELL"); usableShell(sh) {
		return sh
	}
	for _, candidate := range []string{"/bin/zsh", "/bin/bash", "/bin/sh"} {
		if usableShell(candidate) {
			return candidate
		}
	}
	return "/bin/sh"
}

func usableShell(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	if _, ok := allowedLoginShells[filepath.Base(path)]; !ok {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0
}

// loginShellArgv runs program through the user's login shell. A login (and, for zsh and bash, interactive) shell
// reads the user's profile files, which is where PATH entries for node or Homebrew and the user's own CLI
// credentials come from; ukar-core itself, started by launchd or systemd, has neither. program is always one of the
// fixed names in the profile table, never request data.
func loginShellArgv(shell, program string) []string {
	flags := []string{"-l", "-c"}
	switch filepath.Base(shell) {
	case "zsh", "bash":
		flags = []string{"-l", "-i", "-c"}
	}
	argv := append([]string{shell}, flags...)
	return append(argv, "exec "+program)
}

func defaultTerminalLaunchers() map[domainpty.TerminalProfile]terminalLauncher {
	launch := func(program string) terminalLauncher {
		return func() ([]string, error) { return loginShellArgv(terminalShell(), program), nil }
	}
	return map[domainpty.TerminalProfile]terminalLauncher{
		domainpty.TerminalClaudeCode: launch("claude"),
		domainpty.TerminalOpenCode:   launch("opencode"),
	}
}

// sensitiveEnvParts mark variables that carry a credential, wherever they appear in the name.
var sensitiveEnvParts = []string{"TOKEN", "SECRET", "PASSWORD", "PASSWD", "API_KEY", "APIKEY", "PRIVATE_KEY", "CREDENTIAL"}

// sensitiveEnvName reports whether an environment variable of ukar-core must not reach a terminal. ukar-core's own
// configuration (UKAR_*), database connection data and anything named like a credential stay behind; the user's
// login shell re-reads the user's own profile and sets whatever the user keeps there.
func sensitiveEnvName(name string) bool {
	u := strings.ToUpper(name)
	switch {
	case strings.HasPrefix(u, "UKAR_"):
		return true
	case u == "PAT", strings.HasSuffix(u, "_PAT"), strings.HasSuffix(u, "_DSN"), u == "DATABASE_URL":
		return true
	}
	for _, part := range sensitiveEnvParts {
		if strings.Contains(u, part) {
			return true
		}
	}
	return false
}

// terminalEnv is the environment of a terminal session: ukar-core's own minus its secrets, with a terminal type
// the emulator understands and a UTF-8 locale when none is set.
func terminalEnv(parent []string) []string {
	out := make([]string, 0, len(parent)+3)
	hasLocale := false
	for _, kv := range parent {
		name, _, _ := strings.Cut(kv, "=")
		if name == "TERM" || name == "COLORTERM" || sensitiveEnvName(name) {
			continue
		}
		if name == "LANG" || name == "LC_ALL" {
			hasLocale = true
		}
		out = append(out, kv)
	}
	out = append(out, "TERM=xterm-256color", "COLORTERM=truecolor")
	if !hasLocale {
		out = append(out, "LANG=en_US.UTF-8")
	}
	return out
}
