//go:build cgo

// Package main — register_data_extractors_cgo.go (CD-1157)
// CGO build variant: polyglot languages use the tree-sitter (go-tree-sitter, CGO)
// extractors for precise AST-based extraction. Mirrors the non-CGO variant which
// falls back to the regex extractors so the release can cross-compile without a
// C toolchain.
package main

import (
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

// newLanguageExtractors returns the language→Extractor map for the
// CompositeExtractor. CGO build: python/typescript/kotlin/swift/c/cpp/csharp use
// tree-sitter extractors.
func newLanguageExtractors() map[string]domainmap.Extractor {
	return map[string]domainmap.Extractor{
		extractor.Language: extractor.NewGoExtractor(),
		"python":           extractor.NewPyTSExtractor(),
		"typescript":       extractor.NewTSTSExtractor(),
		"kotlin":           extractor.NewKotlinTSExtractor(),
		"rust":             extractor.NewRustExtractor(),
		"swift":            extractor.NewSwiftTSExtractor(),
		"dart":             extractor.NewDartExtractor(),
		"c":                extractor.NewCTSExtractor(),
		"cpp":              extractor.NewCppTSExtractor(),
		"csharp":           extractor.NewCSTSExtractor(),
		"java":             extractor.NewJavaTSExtractor(),
		"lsp":              extractor.NewLSPExtractor(nil),
		"makefile":         extractor.NewMakefileExtractor(),
		"shell":            extractor.NewShellExtractor(),
		"yaml":             extractor.NewYAMLExtractor(),
		"terraform":        extractor.NewTerraformExtractor(),
	}
}
