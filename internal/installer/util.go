package installer

import (
	"fmt"
	"os/exec"
	"strings"
)

func commandExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func commandOutput(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// ExecRunner runs real host commands (production Runner).
type ExecRunner struct{}

func (ExecRunner) Run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	trimmed := strings.TrimSpace(string(out))
	if err != nil {
		if trimmed != "" {
			return trimmed, fmt.Errorf("%s %s: %w — %s", name, strings.Join(args, " "), err, lastLines(trimmed, 3))
		}
		return trimmed, fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return trimmed, nil
}

func (ExecRunner) LookPath(name string) bool { return commandExists(name) }

// lastLines returns at most n trailing lines of s (error context without noise).
func lastLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}

func DetectPkgManager() PkgManager {
	switch DetectOS() {
	case OSMacOS:
		return PkgBrew
	case OSLinux:
		return detectLinuxPkg()
	case OSWindows:
		return PkgWinget
	default:
		return PkgNone
	}
}

func detectLinuxPkg() PkgManager {
	for _, candidate := range []struct {
		cmd string
		pkg PkgManager
	}{
		{"apt-get", PkgApt},
		{"dnf", PkgDnf},
		{"pacman", PkgPacman},
	} {
		if commandExists(candidate.cmd) {
			return candidate.pkg
		}
	}
	return PkgNone
}
