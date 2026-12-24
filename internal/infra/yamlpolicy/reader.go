// Package yamlpolicy provides a PolicyReader that loads governance policy
// definitions from *.yaml files in a directory. Each file must contain a
// top-level "policies" list. Files are merged in alphabetical order.
package yamlpolicy

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// Reader loads Policy definitions from *.yaml files under a directory.
type Reader struct {
	dir string
}

// New constructs a Reader that loads policies from dir.
func New(dir string) *Reader { return &Reader{dir: dir} }

type policyFile struct {
	Policies []kanban.Policy `yaml:"policies"`
}

// Policies walks the configured directory, parses every *.yaml file, and
// returns the merged slice. Files are processed in alphabetical order so
// results are deterministic. An empty directory returns (nil, nil).
func (r *Reader) Policies(_ context.Context) ([]kanban.Policy, error) {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return nil, fmt.Errorf("yamlpolicy: read dir %q: %w", r.dir, err)
	}
	var out []kanban.Policy
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".yaml" {
			continue
		}
		path := filepath.Join(r.dir, e.Name())
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil, fmt.Errorf("yamlpolicy: read %q: %w", path, readErr)
		}
		var pf policyFile
		if parseErr := yaml.Unmarshal(data, &pf); parseErr != nil {
			return nil, fmt.Errorf("yamlpolicy: parse %q: %w", path, parseErr)
		}
		out = append(out, pf.Policies...)
	}
	return out, nil
}
