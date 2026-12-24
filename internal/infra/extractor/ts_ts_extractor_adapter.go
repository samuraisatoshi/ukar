//go:build cgo

// Package extractor — ts_ts_extractor_adapter.go
// TSTSExtractor wraps TSTSFileExtractor into a directory-level domainmap.Extractor.
// Walks the source tree, calls ExtractFile per .ts/.tsx/.js file, and merges results.
// Register under key "typescript" in the CompositeExtractor to replace the regex extractor.
package extractor

import (
	"context"
	"fmt"
	"os"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion
var _ domainmap.Extractor = (*TSTSExtractor)(nil)

// TSTSExtractor adapts TSTSFileExtractor into a domainmap.Extractor.
// It is safe for concurrent Extract calls; each call operates on independent state.
type TSTSExtractor struct {
	fileExt *TSTSFileExtractor
}

// NewTSTSExtractor returns a TSTSExtractor backed by a TSTSFileExtractor.
func NewTSTSExtractor() *TSTSExtractor {
	return &TSTSExtractor{fileExt: NewTSTSFileExtractor()}
}

// Extract implements domainmap.Extractor. Walks opts.Root for TypeScript/JS files
// and calls ExtractFile on each, merging entities and relations into one result.
func (e *TSTSExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	var merged domainmap.ExtractResult
	seenEnt := make(map[string]struct{})
	seenRel := make(map[polyRelKey]struct{})

	err := walkMatchingFiles(ctx, opts.Root, tsExts, opts.IgnorePatterns, func(path string) error {
		source, readErr := os.ReadFile(path)
		if readErr != nil {
			return fmt.Errorf("ts_ts: read %s: %w", path, readErr)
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
		return domainmap.ExtractResult{}, fmt.Errorf("ts_ts extractor: %w", err)
	}
	return merged, nil
}
