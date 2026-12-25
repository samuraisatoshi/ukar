// Package workerfactory implements dual-mode external worker factory probing,
// PATH-safe CLI discovery, OS keyring secret storage, and pure-Go SDK clients.
package workerfactory

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/workerfactory"
)

// ResolveBinary searches PATH plus standard macOS/Linux user bin directories
// so LaunchAgent daemons with minimal PATH still locate installed CLIs (ADR-016).
func ResolveBinary(name string) (string, error) {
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

// DefaultDescriptors returns the canonical built-in factory catalog (ADR-016).
func DefaultDescriptors() []domain.FactoryDescriptor {
	return []domain.FactoryDescriptor{
		{
			ID:          domain.FactoryNative,
			DisplayName: "Native Harness Subagent",
			SupportsACP: false,
			SupportsSDK: false,
		},
		{
			ID:           domain.FactoryGrok,
			DisplayName:  "Grok / xAI",
			LocalCLIs:    []string{"grok"},
			SupportsACP:  true,
			SupportsSDK:  true,
			DefaultModel: "grok-4",
			KeyEnvVar:    "XAI_API_KEY",
		},
		{
			ID:           domain.FactoryGemini,
			DisplayName:  "Gemini / Google",
			LocalCLIs:    []string{"agy", "gemini"},
			SupportsACP:  true,
			SupportsSDK:  true,
			DefaultModel: "gemini-2.5-pro",
			KeyEnvVar:    "GEMINI_API_KEY",
		},
		{
			ID:          domain.FactoryClaude,
			DisplayName: "Claude Code",
			LocalCLIs:   []string{"claude"},
			SupportsACP: false,
			SupportsSDK: false,
			KeyEnvVar:   "ANTHROPIC_API_KEY",
			Extensible:  true,
		},
		{
			ID:          domain.FactoryCodex,
			DisplayName: "Codex",
			LocalCLIs:   []string{"codex"},
			SupportsACP: false,
			SupportsSDK: false,
			KeyEnvVar:   "OPENAI_API_KEY",
			Extensible:  true,
		},
		{
			ID:          domain.FactoryOpenCode,
			DisplayName: "OpenCode",
			LocalCLIs:   []string{"opencode"},
			SupportsACP: false,
			SupportsSDK: false,
			Extensible:  true,
		},
	}
}

// FindDescriptor looks up a factory descriptor by ID.
func FindDescriptor(id domain.FactoryID) (domain.FactoryDescriptor, bool) {
	norm := domain.FactoryID(strings.ToLower(strings.TrimSpace(string(id))))
	for _, d := range DefaultDescriptors() {
		if d.ID == norm {
			return d, true
		}
	}
	return domain.FactoryDescriptor{}, false
}
