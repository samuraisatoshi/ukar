package raghttp

// domainmap_ignore.go — filesystem utility helpers for .domain-and-rag-ignore
// generation (domainmap.generate-ignore-file). Extracted from domainmap.go to
// keep the main handler file within the 550-line limit.

import (
	"bufio"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// readDomainAndRagIgnore reads <root>/.domain-and-rag-ignore and returns the
// non-empty, non-comment lines as a slice of glob patterns. If the file does
// not exist the function returns nil silently (not an error condition). Blank
// lines and lines starting with '#' are filtered out.
func readDomainAndRagIgnore(root string) []string {
	f, err := os.Open(root + "/.domain-and-rag-ignore")
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return nil
	}
	defer f.Close()

	var patterns []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, line)
	}
	return patterns
}

// techStackPatterns returns canonical ignore entries for the tech stack
// detected in root, determined by the presence of well-known marker files.
func techStackPatterns(root string) []ignorePatternEntry {
	type indicator struct {
		file     string
		language string
		patterns []string
	}
	indicators := []indicator{
		{"package.json", "node", []string{"node_modules", "dist", ".next", ".nuxt", "coverage", ".parcel-cache"}},
		{"go.mod", "go", []string{"vendor"}},
		{"pubspec.yaml", "flutter", []string{".dart_tool", ".flutter-plugins", ".flutter-plugins-dependencies", "build"}},
		{"build.gradle", "gradle", []string{".gradle", "build", "out"}},
		{"build.gradle.kts", "gradle", []string{".gradle", "build", "out"}},
		{"requirements.txt", "python", []string{"__pycache__", ".venv", "venv", ".tox", "dist", "build", "*.egg-info"}},
		{"Cargo.toml", "rust", []string{"target"}},
		{"CMakeLists.txt", "cmake", []string{"build", "cmake-build-debug", "cmake-build-release"}},
	}
	seen := map[string]bool{}
	var entries []ignorePatternEntry
	for _, ind := range indicators {
		if _, err := os.Stat(filepath.Join(root, ind.file)); err == nil {
			for _, p := range ind.patterns {
				if !seen[p] {
					seen[p] = true
					entries = append(entries, ignorePatternEntry{Pattern: p, Source: "canonical:" + ind.language})
				}
			}
		}
	}
	return entries
}

// gitignorePatterns reads <root>/.gitignore and returns lines that look like
// directory patterns (no embedded slash, no wildcards except optional leading
// ones) suitable for inclusion in the domain-and-rag-ignore file.
func gitignorePatterns(root string) []string {
	f, err := os.Open(filepath.Join(root, ".gitignore"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		// Accept only simple directory-like patterns (no / in middle, no wildcards except leading)
		clean := strings.TrimPrefix(line, "/")
		if !strings.Contains(clean, "/") {
			out = append(out, clean)
		}
	}
	return out
}

type generateIgnoreFileReq struct {
	WorkspaceID string `json:"workspace_id"`
	Root        string `json:"root,omitempty"`
}

// ignorePatternEntry pairs a pattern with its origin for the generate-ignore-file response.
type ignorePatternEntry struct {
	Pattern string `json:"pattern"`
	Source  string `json:"source"` // "default", "canonical:<lang>", "gitignore"
}

type generateIgnoreFileResp struct {
	Path     string               `json:"path"`
	Patterns []ignorePatternEntry `json:"patterns"`
}

func (h *DomainMapHandlers) handleGenerateIgnoreFile(w http.ResponseWriter, r *http.Request) {
	var req generateIgnoreFileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	root := req.Root
	var wsDir string
	wsFound := false
	if h.wsRepo != nil {
		ws, wsErr := h.wsRepo.FindByID(r.Context(), req.WorkspaceID)
		if wsErr == nil && ws != nil {
			wsDir = ws.Directory
			wsFound = true
		}
		if root == "" {
			if !wsFound {
				httputil.WriteError(w, http.StatusBadRequest, "workspace not found and root not provided")
				return
			}
			root = wsDir
		}
	}
	if root == "" {
		httputil.WriteError(w, http.StatusBadRequest, "root is required")
		return
	}

	// Confine root (falling back to the registered workspace's directory,
	// same convention as resolveAnalyzeOptions/CD-957) before ANY
	// filesystem access below: techStackPatterns/gitignorePatterns read
	// from root, and os.WriteFile writes .domain-and-rag-ignore into it. An
	// unconfined root= was a path-traversal write primitive (OWASP A01/A05)
	// — every analyze-family handler already routes through confineRoot via
	// resolveAnalyzeOptions; this one, added separately, never did
	// (CD-DOMAINMAP-ROOTS-HARDENING achado #3). Same accepted tradeoff as
	// handleRootsAdd (domainmap_roots.go, round-1 review Minor #4): a
	// deployment with analyzeBase=="" and no resolvable wsDir can no longer
	// generate an ignore file at all — previously this was unconfined, now
	// it's refused, consistent with the rest of the analyze-family surface.
	cleanRoot, cerr := confineRoot(h.analyzeBase, root)
	if cerr != nil && wsDir != "" {
		cleanRoot, cerr = confineRoot(wsDir, root)
	}
	if cerr != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid or out-of-base root")
		return
	}
	root = cleanRoot

	seen := map[string]bool{}
	var entries []ignorePatternEntry

	// Always-on defaults — canonical baseline shared with the RAG workspace
	// walker and the polyglot extractor (CD-DOMAINMAP-DEFAULT-IGNORE-HARDENING),
	// sorted for deterministic output.
	defaults := defaultIgnoreDirNames()
	sort.Strings(defaults)
	for _, p := range defaults {
		if !seen[p] {
			seen[p] = true
			entries = append(entries, ignorePatternEntry{Pattern: p, Source: "default"})
		}
	}

	// Tech stack specific
	for _, e := range techStackPatterns(root) {
		if !seen[e.Pattern] {
			seen[e.Pattern] = true
			entries = append(entries, e)
		}
	}

	// .gitignore patterns
	for _, p := range gitignorePatterns(root) {
		if !seen[p] {
			seen[p] = true
			entries = append(entries, ignorePatternEntry{Pattern: p, Source: "gitignore"})
		}
	}

	// Write file
	outPath := filepath.Join(root, ".domain-and-rag-ignore")
	var sb strings.Builder
	sb.WriteString("# Generated by domainmap.generate-ignore-file — edit as needed\n")
	sb.WriteString("# Format: one glob/prefix pattern per line, # = comment\n\n")
	for _, e := range entries {
		sb.WriteString(e.Pattern + "\n")
	}
	if err := os.WriteFile(outPath, []byte(sb.String()), 0o644); err != nil {
		// A raw os.PathError echoes the full canonical outPath plus errno —
		// the same OWASP A09 discipline domainmap_roots.go already applies
		// (fixed strings, never err.Error(), round-1 review Minor #3).
		httputil.WriteError(w, http.StatusInternalServerError, "write ignore file failed")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, generateIgnoreFileResp{
		Path:     outPath,
		Patterns: entries,
	})
}
