// Package extplugin implements generic out-of-process external plugin discovery,
// invocation, and TTL-cached probing without hardcoding any concrete plugin.
package extplugin

import (
	"fmt"
	"os"

	domain "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
	"gopkg.in/yaml.v3"
)

type registryFile struct {
	Plugins []domain.PluginDescriptor `yaml:"plugins"`
}

// DefaultDescriptors returns built-in empty slice when no external-plugins.yaml is found.
// Keeping defaults free of concrete plugin structs preserves strict decoupling.
func DefaultDescriptors() []domain.PluginDescriptor {
	return nil
}

// LoadDescriptors reads declarative external plugin descriptors from a YAML file.
// If the file does not exist, it returns nil descriptors and nil error.
func LoadDescriptors(path string) ([]domain.PluginDescriptor, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return DefaultDescriptors(), nil
		}
		return nil, fmt.Errorf("read external plugin registry %s: %w", path, err)
	}
	var file registryFile
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("parse external plugin registry %s: %w", path, err)
	}
	for i, d := range file.Plugins {
		if d.Name == "" || d.MinVersion == "" || (d.Binary == "" && d.EnvMCPCmd == "" && d.EnvUnixSocket == "" && d.EnvHTTPURL == "") {
			return nil, fmt.Errorf("external plugin entry %d requires name, min_version, and a binary or remote transport env", i)
		}
	}
	return file.Plugins, nil
}
