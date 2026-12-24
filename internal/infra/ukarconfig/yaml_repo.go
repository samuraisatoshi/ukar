package ukarconfig

import (
	"errors"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ukarconfig"
)

// YAMLConfigRepo persists UkarConfig to a YAML file.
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

func (r *YAMLConfigRepo) Save(cfg domain.UkarConfig) error {
	if err := os.MkdirAll(filepath.Dir(r.path), 0o755); err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(r.path, data, 0o644)
}
