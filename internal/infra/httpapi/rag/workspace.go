package raghttp

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// FileIndexRegistry tracks per-path content hashes for delta RAG indexing.
// Files whose hash matches the previous call are skipped (not re-embedded).
type FileIndexRegistry struct {
	mu     sync.Mutex
	hashes map[string][32]byte
}

// globalFileIndex is the process-lifetime registry for workspace delta indexing.
var globalFileIndex = &FileIndexRegistry{hashes: make(map[string][32]byte)}

// ragIgnoreFilename is the per-project ignore-list read by all RAG walkers.
const ragIgnoreFilename = ".domain-and-rag-ignore"

// ragDefaultIgnore is the canonical baseline of directory/file patterns
// excluded from every RAG walk, sourced from domainmap.DefaultIgnoreDirs
// (single source of truth shared with the polyglot extractor and the
// ignore-file generator, CD-DOMAINMAP-DEFAULT-IGNORE-HARDENING).
var ragDefaultIgnore = defaultIgnoreDirNames()

func defaultIgnoreDirNames() []string {
	names := make([]string, 0, len(domainmap.DefaultIgnoreDirs))
	for name := range domainmap.DefaultIgnoreDirs {
		names = append(names, name)
	}
	return names
}

// readIgnorePatterns reads <rootDir>/.domain-and-rag-ignore and returns the
// UNION of ragDefaultIgnore with any additional non-empty, non-comment lines
// found in the file. The canonical baseline is always included — a workspace
// whose ignore file is absent, empty, or simply forgets an entry (e.g.
// "node_modules") is never left unprotected, since the file only ever adds
// patterns on top of the baseline, never replaces it.
func readIgnorePatterns(rootDir string) []string {
	patterns := append([]string(nil), ragDefaultIgnore...)

	path := filepath.Join(rootDir, ragIgnoreFilename)
	f, err := os.Open(path)
	if err != nil {
		return patterns // file absent or unreadable — baseline only
	}
	defer f.Close()

	seen := make(map[string]bool, len(patterns))
	for _, p := range patterns {
		seen[p] = true
	}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || seen[line] {
			continue
		}
		seen[line] = true
		patterns = append(patterns, line)
	}
	return patterns
}

// ragMatchesIgnore reports whether relPath (forward-slash, relative to root)
// matches any of the caller-supplied ignore patterns. Each pattern is tested
// as a filepath.Match glob and as a directory-prefix match so that a pattern
// like "node_modules" also excludes "node_modules/foo/bar.ts".
func ragMatchesIgnore(relPath string, patterns []string) bool {
	for _, p := range patterns {
		if p == "" {
			continue
		}
		p = strings.TrimRight(p, "/")
		if matched, _ := filepath.Match(p, relPath); matched {
			return true
		}
		// Prefix match: "vendor" → skip "vendor/foo/bar.go".
		if strings.HasPrefix(relPath, p+"/") || relPath == p {
			return true
		}
	}
	return false
}

// walkWorkspace walks root and returns discoverable .go/.ts/.md files as
// Documents, plus counts of unchanged (skipped) and unreadable (error) files.
// Hidden directories (name starts with ".") are always skipped. Additional
// exclusions are read from <root>/.domain-and-rag-ignore; if that file is
// absent the ragDefaultIgnore list is used.
func walkWorkspace(root string, reg *FileIndexRegistry) (docs []domrag.Document, skipped, errCount int) {
	ignorePatterns := readIgnorePatterns(root)

	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			errCount++
			return nil
		}

		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)

		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			if ragMatchesIgnore(rel, ignorePatterns) {
				return filepath.SkipDir
			}
			return nil
		}

		if ragMatchesIgnore(rel, ignorePatterns) {
			return nil
		}

		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".go" && ext != ".ts" && ext != ".md" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			errCount++
			return nil
		}
		hash := sha256.Sum256(data)
		if reg.unchanged(path, hash) {
			skipped++
			return nil
		}
		reg.record(path, hash)
		docs = append(docs, domrag.Document{
			ID:     fmt.Sprintf("ws:%s", rel),
			Source: rel,
			Text:   string(data),
			Metadata: map[string]string{"source": rel, "ext": ext},
		})
		return nil
	})
	return
}


func (r *FileIndexRegistry) unchanged(path string, hash [32]byte) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	prev, ok := r.hashes[path]
	return ok && prev == hash
}

func (r *FileIndexRegistry) record(path string, hash [32]byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hashes[path] = hash
}
