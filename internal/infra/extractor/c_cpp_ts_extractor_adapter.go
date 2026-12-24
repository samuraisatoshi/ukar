//go:build cgo

// Package extractor — c_cpp_ts_extractor_adapter.go
// CTSExtractor and CppTSExtractor wrap their respective FileExtractors into
// directory-level domainmap.Extractor implementations.
// Register "c"→CTSExtractor and "cpp"→CppTSExtractor in the CompositeExtractor.
package extractor

import (
	"context"
	"fmt"
	"os"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertions
var _ domainmap.Extractor = (*CTSExtractor)(nil)
var _ domainmap.Extractor = (*CppTSExtractor)(nil)

var cTSExts = map[string]bool{".c": true, ".h": true}
var cppTSExts = map[string]bool{".cpp": true, ".cc": true, ".cxx": true, ".hpp": true, ".hh": true}

// ---------------------------------------------------------------------------
// CTSExtractor — directory-level C extractor
// ---------------------------------------------------------------------------

// CTSExtractor adapts CTSFileExtractor into a domainmap.Extractor.
type CTSExtractor struct {
	fileExt *CTSFileExtractor
}

// NewCTSExtractor returns a CTSExtractor backed by a CTSFileExtractor.
func NewCTSExtractor() *CTSExtractor {
	return &CTSExtractor{fileExt: NewCTSFileExtractor()}
}

// Extract implements domainmap.Extractor. Walks opts.Root for C files (.c/.h)
// and calls ExtractFile on each, merging entities and relations.
func (e *CTSExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	var merged domainmap.ExtractResult
	seenEnt := make(map[string]struct{})
	seenRel := make(map[polyRelKey]struct{})

	err := walkMatchingFiles(ctx, opts.Root, cTSExts, opts.IgnorePatterns, func(path string) error {
		source, readErr := os.ReadFile(path)
		if readErr != nil {
			return fmt.Errorf("c_ts: read %s: %w", path, readErr)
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
		return domainmap.ExtractResult{}, fmt.Errorf("c_ts extractor: %w", err)
	}
	return merged, nil
}

// ---------------------------------------------------------------------------
// CppTSExtractor — directory-level C++ extractor
// ---------------------------------------------------------------------------

// CppTSExtractor adapts CppTSFileExtractor into a domainmap.Extractor.
type CppTSExtractor struct {
	fileExt *CppTSFileExtractor
}

// NewCppTSExtractor returns a CppTSExtractor backed by a CppTSFileExtractor.
func NewCppTSExtractor() *CppTSExtractor {
	return &CppTSExtractor{fileExt: NewCppTSFileExtractor()}
}

// Extract implements domainmap.Extractor. Walks opts.Root for C++ files
// (.cpp/.cc/.cxx/.hpp/.hh) and calls ExtractFile on each, merging results.
func (e *CppTSExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	var merged domainmap.ExtractResult
	seenEnt := make(map[string]struct{})
	seenRel := make(map[polyRelKey]struct{})

	err := walkMatchingFiles(ctx, opts.Root, cppTSExts, opts.IgnorePatterns, func(path string) error {
		source, readErr := os.ReadFile(path)
		if readErr != nil {
			return fmt.Errorf("cpp_ts: read %s: %w", path, readErr)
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
		return domainmap.ExtractResult{}, fmt.Errorf("cpp_ts extractor: %w", err)
	}
	return merged, nil
}
