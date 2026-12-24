// Package extractor — terraform_extractor.go
// TerraformFileExtractor + TerraformExtractor: CD-1007.
// Extracts resource/variable/output/module/data/locals blocks from .tf files
// and references to modules, vars, and data sources via regex line scanning.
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

var _ domainmap.FileExtractor = (*TerraformFileExtractor)(nil)
var _ domainmap.Extractor = (*TerraformExtractor)(nil)

var (
	tfResourceRE  = regexp.MustCompile(`^resource\s+"([^"]+)"\s+"([^"]+)"\s*\{`)
	tfDataRE      = regexp.MustCompile(`^data\s+"([^"]+)"\s+"([^"]+)"\s*\{`)
	tfVariableRE  = regexp.MustCompile(`^variable\s+"([^"]+)"\s*\{`)
	tfOutputRE    = regexp.MustCompile(`^output\s+"([^"]+)"\s*\{`)
	tfModuleRE    = regexp.MustCompile(`^module\s+"([^"]+)"\s*\{`)
	tfLocalsRE    = regexp.MustCompile(`^locals\s*\{`)
	tfModuleRefRE = regexp.MustCompile(`\bmodule\.([A-Za-z_][A-Za-z0-9_-]*)\.`)
	tfVarRefRE    = regexp.MustCompile(`\bvar\.([A-Za-z_][A-Za-z0-9_-]*)`)
	tfDataRefRE   = regexp.MustCompile(`\bdata\.([A-Za-z_][A-Za-z0-9_-]*)\.([A-Za-z_][A-Za-z0-9_-]*)\.`)
)

var tfExts = map[string]bool{".tf": true}

// TerraformFileExtractor implements domainmap.FileExtractor for Terraform files.
type TerraformFileExtractor struct{}

// NewTerraformFileExtractor returns a ready-to-use TerraformFileExtractor.
func NewTerraformFileExtractor() *TerraformFileExtractor { return &TerraformFileExtractor{} }

// ExtractFile implements domainmap.FileExtractor.
func (e *TerraformFileExtractor) ExtractFile(path string, source []byte, workspaceID string) (domainmap.ExtractResult, error) {
	var result domainmap.ExtractResult
	seenEnts := make(map[string]struct{})
	seenRels := make(map[polyRelKey]struct{})

	addEnt := func(fqn string, kind domainmap.EntityKind, name string, line int, meta map[string]string) {
		if _, seen := seenEnts[fqn]; seen {
			return
		}
		seenEnts[fqn] = struct{}{}
		ent, err := domainmap.NewCodeEntity(fqn, kind, name, path, path, line, workspaceID, "", meta)
		if err != nil {
			return
		}
		result.Entities = append(result.Entities, ent)
	}

	addRel := func(from, to string, kind domainmap.RelationKind, conf float32) {
		if from == "" || to == "" || from == to {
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

	// File-level anchor used as relation source for cross-block references.
	fileFQN := path + ".#file"
	addEnt(fileFQN, domainmap.EntityKindPackage, filepath.Base(path), 0, nil)

	lines := strings.Split(string(source), "\n")
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
			continue
		}
		lineNum := i + 1

		if m := tfResourceRE.FindStringSubmatch(trimmed); m != nil {
			rType, rName := m[1], m[2]
			name := rType + "." + rName
			addEnt(path+"."+name, domainmap.EntityKindStruct, name, lineNum,
				tfResourceMeta(rType, tfLiteralAttrs(lines, i)))
			continue
		}
		if m := tfDataRE.FindStringSubmatch(trimmed); m != nil {
			dtype, dname := m[1], m[2]
			name := "data." + dtype + "." + dname
			addEnt(path+"."+name, domainmap.EntityKindStruct, name, lineNum,
				map[string]string{"tf_block": "data", "tf_type": dtype})
			continue
		}
		if m := tfVariableRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			addEnt(path+".var."+name, domainmap.EntityKindVar, name, lineNum,
				map[string]string{"tf_block": "variable"})
			continue
		}
		if m := tfOutputRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			addEnt(path+".output."+name, domainmap.EntityKindFunc, name, lineNum,
				map[string]string{"tf_block": "output"})
			continue
		}
		if m := tfModuleRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			addEnt(path+".module."+name, domainmap.EntityKindPackage, name, lineNum,
				map[string]string{"tf_block": "module"})
			continue
		}
		if tfLocalsRE.MatchString(trimmed) {
			addEnt(path+".locals", domainmap.EntityKindConst, "locals", lineNum,
				map[string]string{"tf_block": "locals"})
		}
	}

	// Reference pass: extract all module/var/data references from file body.
	// Relations originate from the file anchor so impact/where-is queries work.
	content := string(source)
	for _, m := range tfModuleRefRE.FindAllStringSubmatch(content, -1) {
		targetFQN := path + ".module." + m[1]
		addRel(fileFQN, targetFQN, domainmap.RelationKindReferences, 0.7)
	}
	for _, m := range tfVarRefRE.FindAllStringSubmatch(content, -1) {
		targetFQN := path + ".var." + m[1]
		addRel(fileFQN, targetFQN, domainmap.RelationKindDepends, 0.8)
	}
	for _, m := range tfDataRefRE.FindAllStringSubmatch(content, -1) {
		targetFQN := path + ".data." + m[1] + "." + m[2]
		addRel(fileFQN, targetFQN, domainmap.RelationKindReferences, 0.7)
	}

	return result, nil
}

// TerraformExtractor wraps TerraformFileExtractor as a directory-level domainmap.Extractor.
type TerraformExtractor struct{ fe *TerraformFileExtractor }

// NewTerraformExtractor returns a ready-to-use TerraformExtractor.
func NewTerraformExtractor() *TerraformExtractor {
	return &TerraformExtractor{fe: NewTerraformFileExtractor()}
}

// Extract implements domainmap.Extractor.
func (e *TerraformExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	var combined domainmap.ExtractResult
	err := walkMatchingFiles(ctx, opts.Root, tfExts, opts.IgnorePatterns, func(path string) error {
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
		return domainmap.ExtractResult{}, fmt.Errorf("terraform extractor: %w", err)
	}
	return combined, nil
}
