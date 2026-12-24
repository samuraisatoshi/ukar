package domainmap

// DefaultIgnoreDirs is the single canonical set of directory names never
// descended into by domainmap analysis or RAG indexing, regardless of
// whether a workspace defines (or completes) its own .domain-and-rag-ignore
// file (CD-DOMAINMAP-DEFAULT-IGNORE-HARDENING). A workspace that forgets to
// list "node_modules" must still never have it walked — this baseline is
// additive to, never replaced by, workspace-specific ignore patterns.
//
// Derived from the union of the three previously-diverging hardcoded lists
// in this codebase (internal/infra/extractor, internal/infra/httpapi/rag ×2)
// plus a read-only sample of three real multi-stack workspaces (Flutter +
// native Android/iOS mobile app, Node/TS backend, Node/TS frontend), which
// surfaced entries (bin, tmp, cache, .cxx, Pods, .swiftpm, .pytest_cache, …)
// none of the three lists covered on their own.
var DefaultIgnoreDirs = map[string]bool{
	// VCS / agent & editor tooling — never source.
	".git": true, ".ukar": true, ".claude": true,
	".opencode": true, ".github": true, ".vscode": true, ".idea": true, ".vs": true,

	// Node / JS / TS / web build & dependency artifacts.
	"node_modules": true, "dist": true, "build": true, "out": true,
	"coverage": true, ".next": true, ".nuxt": true, ".turbo": true,
	".expo": true, ".parcel-cache": true, ".cache": true, ".angular": true,
	".yarn": true, ".pnpm-store": true, "bower_components": true,

	// Go.
	"vendor": true,

	// Python.
	"__pycache__": true, ".venv": true, "venv": true, ".tox": true,
	".pytest_cache": true, ".ruff_cache": true, ".mypy_cache": true,

	// JVM / Android.
	".gradle": true, "target": true, ".cxx": true, ".kotlin": true,

	// Flutter / Dart.
	".dart_tool": true, ".flutter-plugins": true,
	".flutter-plugins-dependencies": true, ".pub-cache": true,

	// iOS / Swift.
	"Pods": true, "DerivedData": true, ".swiftpm": true, ".build": true,
	"xcuserdata": true, "Carthage": true,

	// IaC.
	".terraform": true, ".serverless": true,

	// Generic build/temp/log artifacts confirmed in real workspace samples.
	"bin": true, "tmp": true, "temp": true, "cache": true,
	"logs": true, "log": true, "artifacts": true,
	"generated": true, "Generated": true,
}
