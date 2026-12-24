//go:build cgo

// Package extractor — py_ts_extractor_adapter.go
// PyTSExtractor wraps PyTSFileExtractor into a directory-level domainmap.Extractor.
// Walks the source tree, calls ExtractFile per .py file, and merges results.
// Register under key "python" in the CompositeExtractor to replace the regex extractor.
package extractor

import (
	"context"
	"fmt"
	"os"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion
var _ domainmap.Extractor = (*PyTSExtractor)(nil)

var pyTSExts = map[string]bool{".py": true}

// PyTSExtractor adapts PyTSFileExtractor into a domainmap.Extractor.
// Safe for concurrent Extract calls; each call operates on independent state.
type PyTSExtractor struct {
	fileExt *PyTSFileExtractor
}

// NewPyTSExtractor returns a PyTSExtractor backed by a PyTSFileExtractor.
func NewPyTSExtractor() *PyTSExtractor {
	return &PyTSExtractor{fileExt: NewPyTSFileExtractor()}
}

// Extract implements domainmap.Extractor. Walks opts.Root for Python files
// and calls ExtractFile on each, merging entities and relations into one result.
func (e *PyTSExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	var merged domainmap.ExtractResult
	seenEnt := make(map[string]struct{})
	seenRel := make(map[polyRelKey]struct{})

	err := walkMatchingFiles(ctx, opts.Root, pyTSExts, opts.IgnorePatterns, func(path string) error {
		source, readErr := os.ReadFile(path)
		if readErr != nil {
			return fmt.Errorf("py_ts: read %s: %w", path, readErr)
		}
		res, extractErr := e.fileExt.ExtractFile(path, source, opts.WorkspaceID)
		if extractErr != nil {
			return extractErr
		}
		for _, ent := range res.Entities {
			if _, seen := seenEnt[ent.FQN]; seen {
				continue
			}
			seenEnt[ent.FQN] = struct{}{}
			merged.Entities = append(merged.Entities, ent)
		}
		for _, rel := range res.Relations {
			k := polyRelKey{rel.From, rel.To, rel.Kind}
			if _, seen := seenRel[k]; seen {
				continue
			}
			seenRel[k] = struct{}{}
			merged.Relations = append(merged.Relations, rel)
		}
		return nil
	})
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("py_ts extractor: %w", err)
	}
	return merged, nil
}
