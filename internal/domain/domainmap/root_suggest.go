package domainmap

// root_suggest.go — deterministic project-structure detection for the
// "Gerar domain map" assisted guide (CD-WEB-DOMAINMAP-WIZARD, T01).
//
// SuggestRoots walks a workspace filesystem and proposes analysis roots that
// ALREADY satisfy the disjoint-root rule enforced by AddRoot/PathsOverlap, so
// the web wizard can present a confirm-and-apply list instead of making the
// user reverse-engineer the overlap constraints. It is pure domain logic over
// io/fs (no infra import, fully table-testable with fstest.MapFS); path
// confinement against the real base stays an infra concern (confineRoot),
// applied by the HTTP handler before anything is displayed or persisted.
//
// Design principle (agreed with the product owner, scope doc): deterministic
// detection is the backbone and the sole source of applied roots; the AI
// advisory layer (T03) only annotates these suggestions, it never adds a root.

import (
	"io/fs"
	"path"
	"strings"
)

// Supported source languages for a suggested root.
const (
	LangGo         = "go"
	LangTypeScript = "typescript"
	LangJavaScript = "javascript"
	LangKotlin     = "kotlin"
	LangRust       = "rust"
	LangJava       = "java"
	LangPython     = "python"
)

// RootSuggestion is one proposed analysis root. Path is workspace-relative and
// slash-separated ("." means the workspace root itself). Name is a generated,
// already-valid identifier (NewDomainRoot would accept it). Registered is set
// by the caller (not the scanner) when the Path matches an already-registered
// DomainRoot, so the UI shows it as registered rather than as a new suggestion.
type RootSuggestion struct {
	Path       string  `json:"path"`
	Name       string  `json:"name"`
	Language   string  `json:"language"`
	Reason     string  `json:"reason"`
	Confidence float64 `json:"confidence"`
	Registered bool    `json:"registered"`
}

// SuggestOptions bounds the walk. Zero values fall back to safe defaults so a
// caller may pass SuggestOptions{}.
type SuggestOptions struct {
	// MaxDepth caps how deep below the workspace root the walk descends
	// (root entries are depth 1). Default suggestDefaultMaxDepth.
	MaxDepth int
	// MaxFiles caps how many entries are visited before the walk stops
	// early (a safety bound against pathological trees). Default
	// suggestDefaultMaxFiles.
	MaxFiles int
	// IgnoreDirs is the set of directory base names pruned before descending
	// (merged with the built-in defaults). nil uses only the defaults.
	IgnoreDirs map[string]bool
}

const (
	suggestDefaultMaxDepth = 8
	suggestDefaultMaxFiles = 60000
)

// defaultIgnoreDirs are pruned before descending: dependency caches, build
// output, VCS metadata and test fixtures never contain a project's own source
// roots and would otherwise produce spurious or overlapping suggestions.
func defaultIgnoreDirs() map[string]bool {
	return map[string]bool{
		"node_modules": true, "vendor": true, "dist": true, "build": true,
		"out": true, ".next": true, ".nuxt": true, ".svelte-kit": true,
		".gradle": true, ".git": true, ".hg": true, ".svn": true,
		"target": true, "__pycache__": true, ".venv": true, "venv": true,
		".tox": true, ".mypy_cache": true, ".pytest_cache": true,
		".idea": true, ".vscode": true, "testdata": true, "coverage": true,
		"spa": true, // embedded web build output
	}
}

// manifest base names → the language they indicate.
var manifestLang = map[string]string{
	"go.mod":           LangGo,
	"package.json":     LangJavaScript, // upgraded to typescript if tsconfig present
	"build.gradle":     LangKotlin,
	"build.gradle.kts": LangKotlin,
	"settings.gradle":  LangKotlin,
	"Cargo.toml":       LangRust,
	"pom.xml":          LangJava,
	"pyproject.toml":   LangPython,
	"setup.py":         LangPython,
}

// humanReason renders the reason string shown to the user for a language.
func humanReason(lang string, hasTSConfig bool) string {
	switch lang {
	case LangGo:
		return "módulo Go (go.mod)"
	case LangTypeScript:
		return "package.json + tsconfig.json"
	case LangJavaScript:
		if hasTSConfig {
			return "package.json + tsconfig.json"
		}
		return "package.json"
	case LangKotlin:
		return "projeto Gradle (build.gradle)"
	case LangRust:
		return "crate Rust (Cargo.toml)"
	case LangJava:
		return "projeto Maven (pom.xml)"
	case LangPython:
		return "projeto Python (pyproject.toml/setup.py)"
	default:
		return "manifest de projeto"
	}
}

// dirInfo accumulates, per directory, the manifest base names found directly in
// it and whether it directly contains Go source files.
type dirInfo struct {
	manifests map[string]bool
	hasGoFile bool
}

// SuggestRoots walks fsys and returns deterministic root suggestions ordered by
// path. The result is disjoint (no suggestion's Path is an ancestor of
// another's) and every Name is a valid DomainRoot identifier.
func SuggestRoots(fsys fs.FS, opts SuggestOptions) ([]RootSuggestion, error) {
	if opts.MaxDepth <= 0 {
		opts.MaxDepth = suggestDefaultMaxDepth
	}
	if opts.MaxFiles <= 0 {
		opts.MaxFiles = suggestDefaultMaxFiles
	}
	ignore := defaultIgnoreDirs()
	for k, v := range opts.IgnoreDirs {
		ignore[k] = v
	}

	dirs, err := scanDirs(fsys, opts, ignore)
	if err != nil {
		return nil, err
	}
	return buildSuggestions(dirs), nil
}

// scanDirs performs the single bounded walk, collecting per-directory manifest
// and Go-source presence. Symlinks are never followed (fs.WalkDir does not
// traverse them), ignore dirs are pruned before descending, and the walk stops
// once MaxFiles entries are visited.
func scanDirs(fsys fs.FS, opts SuggestOptions, ignore map[string]bool) (map[string]*dirInfo, error) {
	dirs := map[string]*dirInfo{}
	visited := 0

	walkErr := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			// A single unreadable entry must not abort detection of the
			// rest of the tree; skip it (and its subtree if a dir).
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		visited++
		if visited > opts.MaxFiles {
			return fs.SkipAll
		}
		if d.IsDir() {
			if p == "." {
				return nil
			}
			base := path.Base(p)
			if ignore[base] || strings.HasPrefix(base, ".") && base != "." {
				return fs.SkipDir
			}
			if depthOf(p) >= opts.MaxDepth {
				return fs.SkipDir
			}
			return nil
		}
		// Regular file: record manifest / tsconfig / Go-source signals on
		// its dir. tsconfig.json is tracked (though not a manifest on its
		// own) so a package.json dir is classified TypeScript vs JavaScript.
		base := path.Base(p)
		_, isManifest := manifestLang[base]
		isGoSrc := strings.HasSuffix(base, ".go") && !strings.HasSuffix(base, "_test.go")
		if !isManifest && base != "tsconfig.json" && !isGoSrc {
			return nil
		}
		dir := path.Dir(p)
		info := dirs[dir]
		if info == nil {
			info = &dirInfo{manifests: map[string]bool{}}
			dirs[dir] = info
		}
		if isManifest || base == "tsconfig.json" {
			info.manifests[base] = true
		}
		if isGoSrc {
			info.hasGoFile = true
		}
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	return dirs, nil
}

// depthOf returns the slash depth of a slash-separated relative path ("." → 0,
// "a" → 1, "a/b" → 2).
func depthOf(p string) int {
	if p == "." || p == "" {
		return 0
	}
	return strings.Count(p, "/") + 1
}

// classifyManifestDir returns the language of a directory's manifests, or ""
// if it holds no recognised manifest. A package.json with a sibling
// tsconfig.json is TypeScript rather than JavaScript.
func classifyManifestDir(info *dirInfo) (lang string, hasTSConfig bool) {
	if info == nil || len(info.manifests) == 0 {
		return "", false
	}
	hasTSConfig = info.manifests["tsconfig.json"]
	// Deterministic precedence so a dir with several manifests resolves to a
	// single language.
	order := []string{"go.mod", "build.gradle.kts", "build.gradle", "settings.gradle", "pom.xml", "Cargo.toml", "pyproject.toml", "setup.py", "package.json"}
	for _, m := range order {
		if info.manifests[m] {
			l := manifestLang[m]
			if m == "package.json" && hasTSConfig {
				l = LangTypeScript
			}
			return l, hasTSConfig
		}
	}
	return "", hasTSConfig
}
