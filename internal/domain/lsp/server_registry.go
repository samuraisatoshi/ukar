// Package lsp — server_registry.go
// ServerRegistry maps language identifiers to the ordered list of LSP server
// binaries to try. Probe() uses exec.LookPath to report which binary is
// available on the current machine without starting a process.
package lsp

import (
	"os/exec"
	"strings"
)

// ProbeStatus reports whether an LSP server binary is available.
type ProbeStatus string

const (
	ProbeStatusOK      ProbeStatus = "ok"
	ProbeStatusMissing ProbeStatus = "missing"
)

// ProbeResult is returned by Registry.Probe for a single language.
type ProbeResult struct {
	Language string
	Binary   string
	Status   ProbeStatus
	Path     string // resolved absolute path when Status==ok
}

// Registry maps languages to their candidate binaries and provides Probe().
// Languages not in the map are unknown — Probe returns missing.
type Registry struct {
	entries map[string][]string
}

// serverBinaries is the canonical, explicitly hardcoded language→binary map.
// Each slice is tried in order: the first binary found in $PATH is used.
// swift/sourcekit-lsp is intentionally explicit — the name does not carry
// the language identifier and cannot be inferred.
var serverBinaries = map[string][]string{
	"go":         {"gopls"},
	"typescript": {"typescript-language-server", "tsserver"},
	"javascript": {"typescript-language-server", "tsserver"},
	"python":     {"pyright-langserver", "pylsp", "python-language-server"},
	"rust":       {"rust-analyzer"},
	"kotlin":     {"kotlin-language-server"},
	"dart":       {"dart"},
	"c":          {"clangd"},
	"cpp":        {"clangd"},
	"csharp":     {"csharp-ls", "OmniSharp"},
	"swift":      {"sourcekit-lsp"},
	"java":       {"eclipse.jdt.ls"},
	"bash":       {"bash-language-server"},
	"shell":      {"bash-language-server"},
	"terraform":  {"terraform-ls"},
	"hcl":        {"terraform-ls"},
	"yaml":       {"yaml-language-server"},
	"json":       {"vscode-json-languageserver", "vscode-json-language-server"}, // both names used by different npm versions
	"toml":       {"taplo"},
	"dockerfile": {"docker-langserver"},
}

// DefaultRegistry is the package-level registry backed by serverBinaries.
var DefaultRegistry = NewRegistry(serverBinaries)

// NewRegistry builds a Registry from a custom map (useful in tests).
func NewRegistry(entries map[string][]string) *Registry {
	cp := make(map[string][]string, len(entries))
	for lang, bins := range entries {
		b := make([]string, len(bins))
		copy(b, bins)
		cp[strings.ToLower(lang)] = b
	}
	return &Registry{entries: cp}
}

// Probe resolves the first available binary for language. Returns missing when
// no candidate is found in $PATH or the language is unknown.
func (r *Registry) Probe(language string) ProbeResult {
	lang := strings.ToLower(language)
	candidates, ok := r.entries[lang]
	if !ok {
		return ProbeResult{Language: lang, Status: ProbeStatusMissing}
	}
	for _, bin := range candidates {
		if path, err := exec.LookPath(bin); err == nil {
			return ProbeResult{Language: lang, Binary: bin, Status: ProbeStatusOK, Path: path}
		}
	}
	return ProbeResult{Language: lang, Binary: candidates[0], Status: ProbeStatusMissing}
}

// ProbeAll returns one ProbeResult per registered language.
func (r *Registry) ProbeAll() []ProbeResult {
	results := make([]ProbeResult, 0, len(r.entries))
	for lang := range r.entries {
		results = append(results, r.Probe(lang))
	}
	return results
}

// Languages returns all language keys registered.
func (r *Registry) Languages() []string {
	langs := make([]string, 0, len(r.entries))
	for lang := range r.entries {
		langs = append(langs, lang)
	}
	return langs
}
