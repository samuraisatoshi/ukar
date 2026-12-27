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
// Search order: explicit path -> $UKAR_AI_CONFIG_PATH -> ./config/ai-providers.yaml
// -> $REPO_ROOT/config/ai-providers.yaml. If no file exists, returns an empty
// AIConfig so callers fail closed with ErrNotConfigured instead of hardcoding.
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

func resolveAIConfigPath(explicit string) string {
	if p := strings.TrimSpace(explicit); p != "" {
		return p
	}
	if p := strings.TrimSpace(os.Getenv("UKAR_AI_CONFIG_PATH")); p != "" {
		return p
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
