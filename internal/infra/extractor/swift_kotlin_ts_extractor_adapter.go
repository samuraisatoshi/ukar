//go:build cgo

// Package extractor — swift_kotlin_ts_extractor_adapter.go
// SwiftTSExtractor and KotlinTSExtractor wrap their respective FileExtractors
// into directory-level domainmap.Extractor implementations.
// Register "swift"→SwiftTSExtractor and "kotlin"→KotlinTSExtractor in the CompositeExtractor.
package extractor

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertions
var _ domainmap.Extractor = (*SwiftTSExtractor)(nil)
var _ domainmap.Extractor = (*KotlinTSExtractor)(nil)

var swiftTSExts = map[string]bool{".swift": true}
var kotlinTSExts = map[string]bool{".kt": true, ".kts": true}

// ---------------------------------------------------------------------------
// SwiftTSExtractor — directory-level Swift extractor
// ---------------------------------------------------------------------------

// SwiftTSExtractor adapts SwiftTSFileExtractor into a domainmap.Extractor.
type SwiftTSExtractor struct {
	fileExt *SwiftTSFileExtractor
}

// NewSwiftTSExtractor returns a SwiftTSExtractor backed by a SwiftTSFileExtractor.
func NewSwiftTSExtractor() *SwiftTSExtractor {
	return &SwiftTSExtractor{fileExt: NewSwiftTSFileExtractor()}
}

// Extract implements domainmap.Extractor. Walks opts.Root for .swift files
// and calls ExtractFile on each, merging entities and relations.
func (e *SwiftTSExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	var merged domainmap.ExtractResult
	seenEnt := make(map[string]struct{})
	seenRel := make(map[polyRelKey]struct{})

	err := walkMatchingFiles(ctx, opts.Root, swiftTSExts, opts.IgnorePatterns, func(path string) error {
		source, readErr := os.ReadFile(path)
		if readErr != nil {
			return fmt.Errorf("swift_ts: read %s: %w", path, readErr)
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
		return domainmap.ExtractResult{}, fmt.Errorf("swift_ts extractor: %w", err)
	}
	return merged, nil
}

// ---------------------------------------------------------------------------
// KotlinTSExtractor — directory-level Kotlin extractor
// ---------------------------------------------------------------------------

// KotlinTSExtractor collects the facts of every Kotlin file of a root and names
// their targets against the whole root.
type KotlinTSExtractor struct{}

// NewKotlinTSExtractor returns a ready-to-use KotlinTSExtractor.
func NewKotlinTSExtractor() *KotlinTSExtractor { return &KotlinTSExtractor{} }

// Extract implements domainmap.Extractor. Walks opts.Root for .kt/.kts files,
// collects the facts of every file, then names every call, supertype and import
// against the whole root, so a target in another file of the root resolves.
func (e *KotlinTSExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	var files []*ktFileFacts
	err := walkMatchingFiles(ctx, opts.Root, kotlinTSExts, opts.IgnorePatterns, func(path string) error {
		source, readErr := os.ReadFile(path)
		if readErr != nil {
			return fmt.Errorf("kotlin_ts: read %s: %w", path, readErr)
		}
		facts, extractErr := ktCollectFacts(path, source, opts.WorkspaceID)
		if extractErr != nil {
			return extractErr
		}
		files = append(files, facts)
		return nil
	})
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("kotlin_ts extractor: %w", err)
	}
	res, stats := ktResolve(files, opts.WorkspaceID)
	slog.Info("kotlin call resolution", "root", opts.Root, "files", stats.Files, "calls", stats.Calls,
		"resolved", stats.Resolved, "external", stats.External, "unresolved", stats.Unresolved)
	return res, nil
}
