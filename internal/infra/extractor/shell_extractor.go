// Package extractor — shell_extractor.go
// ShellFileExtractor + ShellExtractor: CD-1007.
// Extracts function declarations, exported variables, and source-include
// relations from .sh/.bash files via regex-based line scanning.
package extractor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var _ domainmap.FileExtractor = (*ShellFileExtractor)(nil)
var _ domainmap.Extractor = (*ShellExtractor)(nil)

var (
	shFuncDeclRE  = regexp.MustCompile(`^function\s+([A-Za-z_][A-Za-z0-9_]*)`)
	shFuncShortRE = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*\(\s*\)`)
	shExportRE    = regexp.MustCompile(`^export\s+([A-Za-z_][A-Za-z0-9_]*)`)
	shSourceRE    = regexp.MustCompile(`^(?:source|\.)\s+([^\s#;]+)`)
)

var shExts = map[string]bool{".sh": true, ".bash": true}

var shKeywords = map[string]bool{
	"if": true, "while": true, "for": true, "do": true, "then": true,
	"else": true, "elif": true, "fi": true, "done": true,
	"case": true, "esac": true, "in": true,
}

// ShellFileExtractor implements domainmap.FileExtractor for shell scripts.
type ShellFileExtractor struct{}

// NewShellFileExtractor returns a ready-to-use ShellFileExtractor.
func NewShellFileExtractor() *ShellFileExtractor { return &ShellFileExtractor{} }

// ExtractFile implements domainmap.FileExtractor.
func (e *ShellFileExtractor) ExtractFile(path string, source []byte, workspaceID string) (domainmap.ExtractResult, error) {
	var result domainmap.ExtractResult
	seenEnts := make(map[string]struct{})
	seenRels := make(map[polyRelKey]struct{})

	addEnt := func(fqn string, kind domainmap.EntityKind, name string, line int) {
		if _, seen := seenEnts[fqn]; seen {
			return
		}
		seenEnts[fqn] = struct{}{}
		ent, err := domainmap.NewCodeEntity(fqn, kind, name, path, path, line, workspaceID, "", nil)
		if err != nil {
			return
		}
		result.Entities = append(result.Entities, ent)
	}

	addRel := func(from, to string, kind domainmap.RelationKind, conf float32) {
		if from == "" || to == "" {
			return
		}
		k := polyRelKey{from, to, kind}
		if _, seen := seenRels[k]; seen {
			return
		}
		seenRels[k] = struct{}{}
		rel, err := domainmap.NewRelation(from, to, kind, conf, nil)
		if err != nil {
			return
		}
		result.Relations = append(result.Relations, rel)
	}

	scriptFQN := path + ".#script"
	addEnt(scriptFQN, domainmap.EntityKindPackage, filepath.Base(path), 0)

	lines := strings.Split(string(source), "\n")
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		lineNum := i + 1

		if m := shFuncDeclRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			addEnt(path+"."+name, domainmap.EntityKindFunc, name, lineNum)
			continue
		}
		if m := shFuncShortRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			if !shKeywords[name] {
				addEnt(path+"."+name, domainmap.EntityKindFunc, name, lineNum)
			}
			continue
		}
		if m := shExportRE.FindStringSubmatch(trimmed); m != nil {
			varName := m[1]
			if idx := strings.IndexByte(varName, '='); idx != -1 {
				varName = varName[:idx]
			}
			addEnt(path+"."+varName, domainmap.EntityKindVar, varName, lineNum)
			continue
		}
		if m := shSourceRE.FindStringSubmatch(trimmed); m != nil {
			target := strings.Trim(m[1], `"'`)
			addRel(scriptFQN, target, domainmap.RelationKindImports, 0.9)
		}
	}
	return result, nil
}

// ShellExtractor wraps ShellFileExtractor as a directory-level domainmap.Extractor.
type ShellExtractor struct{ fe *ShellFileExtractor }

// NewShellExtractor returns a ready-to-use ShellExtractor.
func NewShellExtractor() *ShellExtractor { return &ShellExtractor{fe: NewShellFileExtractor()} }

// Extract implements domainmap.Extractor.
func (e *ShellExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	var combined domainmap.ExtractResult
	err := walkMatchingFiles(ctx, opts.Root, shExts, opts.IgnorePatterns, func(path string) error {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		rel, _ := filepath.Rel(opts.Root, path)
		rel = filepath.ToSlash(rel)
		r, extractErr := e.fe.ExtractFile(rel, data, opts.WorkspaceID)
		if extractErr != nil {
			return nil
		}
		combined.Entities = append(combined.Entities, r.Entities...)
		combined.Relations = append(combined.Relations, r.Relations...)
		return nil
	})
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("shell extractor: %w", err)
	}
	return combined, nil
}
