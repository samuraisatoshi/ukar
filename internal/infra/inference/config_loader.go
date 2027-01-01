package inference

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
)

const defaultAIProvidersRelPath = "config/ai-providers.yaml"

// LoadAIConfig reads and validates the declarative AI providers YAML.
// If no file exists, returns an empty AIConfig so callers fail closed with ErrNotConfigured.
func LoadAIConfig(explicitPath string) (domaininference.AIConfig, error) {
	path := resolveAIConfigPath(explicitPath)
	if path == "" {
		return domaininference.AIConfig{}, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return domaininference.AIConfig{}, nil
		}
		return domaininference.AIConfig{}, fmt.Errorf("read ai config %s: %w", path, err)
	}
	var cfg domaininference.AIConfig
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return domaininference.AIConfig{}, fmt.Errorf("parse ai config %s: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return domaininference.AIConfig{}, fmt.Errorf("invalid ai config %s: %w", path, err)
	}
	return cfg, nil
}

// ResolveAIConfigPath returns the active AI providers YAML path using the canonical search order:
// explicit -> $UKAR_AI_PROVIDERS_PATH -> $UKAR_AI_CONFIG_PATH -> ~/.ukar/ai-providers.yaml
// -> ~/.ukar/install/config/ai-providers.yaml -> ./config/ai-providers.yaml -> $REPO_ROOT/config/ai-providers.yaml.
func ResolveAIConfigPath() string {
	return resolveAIConfigPath("")
}

func resolveAIConfigPath(explicit string) string {
	if p := strings.TrimSpace(explicit); p != "" {
		return p
	}
	for _, envKey := range []string{"UKAR_AI_PROVIDERS_PATH", "UKAR_AI_CONFIG_PATH"} {
		if p := strings.TrimSpace(os.Getenv(envKey)); p != "" {
			return p
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, cand := range []string{
			filepath.Join(home, ".ukar", "ai-providers.yaml"),
			filepath.Join(home, ".ukar", "install", defaultAIProvidersRelPath),
		} {
			if _, err := os.Stat(cand); err == nil {
				return cand
			}
		}
	}
	if _, err := os.Stat(defaultAIProvidersRelPath); err == nil {
		return defaultAIProvidersRelPath
	}
	if root := strings.TrimSpace(os.Getenv("REPO_ROOT")); root != "" {
		cand := filepath.Join(root, defaultAIProvidersRelPath)
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return ""
}

