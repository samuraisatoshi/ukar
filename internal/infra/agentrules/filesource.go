// Package agentrules holds the adapters of the agentrules context: the file source and the report writers.
// It imports the standard library and the agentrules domain only.
package agentrules

import (
	"context"
	"fmt"
	"os"

	ds "github.com/samuraisatoshi/ukar/internal/domain/agentrules"
)

// Spec names one file to read as a layer. Eager marks a file that loads at each session start.
type Spec struct {
	Name  string
	Path  string
	Eager bool
}

// FileSource reads each spec from the file system. It only reads.
type FileSource struct {
	specs []Spec
}

// NewFileSource returns a source for the given files, in the given order.
func NewFileSource(specs ...Spec) FileSource { return FileSource{specs: specs} }

// Layers reads every file. A file that cannot be read is an error that names the file.
func (s FileSource) Layers(ctx context.Context) ([]ds.Layer, error) {
	out := make([]ds.Layer, 0, len(s.specs))
	for _, sp := range s.specs {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("agentrules: read layer %q: %w", sp.Name, err)
		}
		raw, err := os.ReadFile(sp.Path)
		if err != nil {
			return nil, fmt.Errorf("agentrules: read layer %q from %s: %w", sp.Name, sp.Path, err)
		}
		l, err := ds.NewLayer(sp.Name, string(raw))
		if err != nil {
			return nil, err
		}
		if sp.Eager {
			l = l.AsEager()
		}
		out = append(out, l)
	}
	return out, nil
}
