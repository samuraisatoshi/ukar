package ukarconfig

import (
	"errors"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ukarconfig"
)

// YAMLConfigRepo persists UkarConfig to a YAML file while preserving unrelated sections.
type YAMLConfigRepo struct {
	path string
}

func NewYAMLConfigRepo(path string) *YAMLConfigRepo {
	return &YAMLConfigRepo{path: path}
}

func (r *YAMLConfigRepo) Load() (domain.UkarConfig, error) {
	data, err := os.ReadFile(r.path)
	if errors.Is(err, os.ErrNotExist) {
		return domain.Defaults(), nil
	}
	if err != nil {
		return domain.Defaults(), err
	}
	cfg := domain.Defaults()
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return domain.Defaults(), err
	}
	return cfg, nil
}

// Save updates only the managed UkarConfig keys in the YAML file so unrelated
// sections (ollama, magnitude, kanban, interaction, azure-sync, etc.) are preserved.
func (r *YAMLConfigRepo) Save(cfg domain.UkarConfig) error {
	if err := os.MkdirAll(filepath.Dir(r.path), 0o755); err != nil {
		return err
	}
	merged := make(map[string]any)
	if existing, err := os.ReadFile(r.path); err == nil {
		if err := yaml.Unmarshal(existing, &merged); err != nil {
			return err
		}
		if merged == nil {
			merged = make(map[string]any)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	merged["ollama_url"] = cfg.OllamaURL
	merged["default_model"] = cfg.DefaultModel
	merged["thinking_tier"] = string(cfg.ThinkingTier)
	merged["tool_output_format"] = string(cfg.ToolOutputFormat)
	merged["rag_enabled"] = cfg.RAGEnabled
	merged["max_context_tokens"] = cfg.MaxContextTokens
	merged["docsummary_allow_cloud"] = cfg.DocSummaryAllowCloud

	data, err := yaml.Marshal(merged)
	if err != nil {
		return err
	}
	tmp := r.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, r.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
