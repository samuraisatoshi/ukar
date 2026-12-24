//go:build !cgo

// Package main — register_data_extractors_nocgo.go (CD-1157)
// Non-CGO build variant (portable release cross-compile): the tree-sitter
// extractors require cgo, so python/typescript/kotlin/swift/c/cpp/csharp fall back
// to the regex extractors. The domainmap CompositeExtractor dispatches purely by
// language key, so behaviour is identical apart from reduced (regex) extraction
// precision for these languages. Build with CGO_ENABLED=1 to get tree-sitter.
package main

import (
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

// newLanguageExtractors returns the language→Extractor map for the
// CompositeExtractor. Non-CGO build: polyglot languages use regex extractors.
func newLanguageExtractors() map[string]domainmap.Extractor {
	return map[string]domainmap.Extractor{
		extractor.Language: extractor.NewGoExtractor(),
		"python":           extractor.NewPythonExtractor(),
		"typescript":       extractor.NewTypeScriptExtractor(),
		"kotlin":           extractor.NewKotlinExtractor(),
		"rust":             extractor.NewRustExtractor(),
		"swift":            extractor.NewSwiftExtractor(),
		"dart":             extractor.NewDartExtractor(),
		"c":                extractor.NewCExtractor(),
		"cpp":              extractor.NewCppExtractor(),
		"csharp":           extractor.NewCSharpExtractor(),
		"java":             extractor.NewJavaRegexExtractor(),
		"lsp":              extractor.NewLSPExtractor(nil),
		"makefile":         extractor.NewMakefileExtractor(),
		"shell":            extractor.NewShellExtractor(),
		"yaml":             extractor.NewYAMLExtractor(),
		"terraform":        extractor.NewTerraformExtractor(),
	}
}
