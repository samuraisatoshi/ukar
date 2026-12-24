//go:build cgo

// Package extractor — cs_ts_extractor_adapter.go
// CSTSExtractor wraps CSTSFileExtractor into a directory-level domainmap.Extractor.
// Walks the source tree, calls ExtractFile per .cs file, and merges results.
// Register under key "csharp" in the CompositeExtractor to replace the regex extractor.
package extractor

import (
	"context"
	"fmt"
	"os"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion
var _ domainmap.Extractor = (*CSTSExtractor)(nil)

var csTSExts = map[string]bool{".cs": true}

// CSTSExtractor adapts CSTSFileExtractor into a domainmap.Extractor.
// Safe for concurrent Extract calls; each call operates on independent state.
type CSTSExtractor struct {
	fileExt *CSTSFileExtractor
}

// NewCSTSExtractor returns a CSTSExtractor backed by a CSTSFileExtractor.
func NewCSTSExtractor() *CSTSExtractor {
	return &CSTSExtractor{fileExt: NewCSTSFileExtractor()}
}

// Extract implements domainmap.Extractor. Walks opts.Root for C# files
// and calls ExtractFile on each, merging entities and relations into one result.
func (e *CSTSExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	var merged domainmap.ExtractResult
	seenEnt := make(map[string]struct{})
	seenRel := make(map[polyRelKey]struct{})

	err := walkMatchingFiles(ctx, opts.Root, csTSExts, opts.IgnorePatterns, func(path string) error {
		source, readErr := os.ReadFile(path)
		if readErr != nil {
			return fmt.Errorf("cs_ts: read %s: %w", path, readErr)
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
		return domainmap.ExtractResult{}, fmt.Errorf("cs_ts extractor: %w", err)
	}
	return merged, nil
}
