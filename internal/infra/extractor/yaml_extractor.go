// Package extractor — yaml_extractor.go
// YAMLFileExtractor + YAMLExtractor: CD-1007.
// Extracts services, jobs, resources from .yml/.yaml with schema detection
// (docker-compose, GitHub Actions, Azure Pipelines, Kubernetes, generic).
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

var _ domainmap.FileExtractor = (*YAMLFileExtractor)(nil)
var _ domainmap.Extractor = (*YAMLExtractor)(nil)

var (
	yamlTopKeyRE     = regexp.MustCompile(`^([a-zA-Z_][a-zA-Z0-9_-]*):\s*(.*)$`)
	yaml2IndentKeyRE = regexp.MustCompile(`^  ([a-zA-Z_][a-zA-Z0-9_-]*):\s*(.*)$`)
	yaml4IndentKeyRE = regexp.MustCompile(`^    ([a-zA-Z_][a-zA-Z0-9_-]*):\s*(.*)$`)
	yamlListItemRE   = regexp.MustCompile(`^\s+-\s+(\S+)`)
	yamlInlineListRE = regexp.MustCompile(`\[([^\]]+)\]`)
)

var yamlExts = map[string]bool{".yml": true, ".yaml": true}

// yamlSkipKeys are 2-indent keys that are attributes, not entity names.
var yamlSkipKeys = map[string]bool{
	"image": true, "build": true, "environment": true, "volumes": true,
	"ports": true, "networks": true, "command": true, "entrypoint": true,
	"runs-on": true, "steps": true, "env": true, "outputs": true,
	"secrets": true, "permissions": true, "strategy": true, "with": true,
}

type yamlSchemaKind int

const (
	yamlSchemaGeneric yamlSchemaKind = iota
	yamlSchemaDockerCompose
	yamlSchemaGHActions
	yamlSchemaAzurePipelines
	yamlSchemaKubernetes
)

// YAMLFileExtractor implements domainmap.FileExtractor for YAML files.
type YAMLFileExtractor struct{}

// NewYAMLFileExtractor returns a ready-to-use YAMLFileExtractor.
func NewYAMLFileExtractor() *YAMLFileExtractor { return &YAMLFileExtractor{} }

func detectYAMLSchema(lines []string) yamlSchemaKind {
	// A bare "kind:" is not enough to identify a Kubernetes manifest — UKAR's
	// own DeployManifest format uses "kind:" for the service type (backend/
	// frontend/worker) and has no apiVersion/metadata. Real Kubernetes
	// manifests always pair kind with apiVersion, so require both.
	hasAPIVersion := false
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "apiVersion:") {
			hasAPIVersion = true
			break
		}
	}
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "services:") {
			return yamlSchemaDockerCompose
		}
		if (strings.HasPrefix(t, "jobs:") || strings.HasPrefix(t, "on:")) &&
			!strings.Contains(t, "jobs_") {
			return yamlSchemaGHActions
		}
		if hasAPIVersion && strings.HasPrefix(t, "kind:") {
			return yamlSchemaKubernetes
		}
		if strings.HasPrefix(t, "stages:") || strings.HasPrefix(t, "trigger:") ||
			strings.HasPrefix(t, "pool:") {
			return yamlSchemaAzurePipelines
		}
	}
	return yamlSchemaGeneric
}

// ExtractFile implements domainmap.FileExtractor.
func (e *YAMLFileExtractor) ExtractFile(path string, source []byte, workspaceID string) (domainmap.ExtractResult, error) {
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

	lines := strings.Split(string(source), "\n")
	schema := detectYAMLSchema(lines)

	switch schema {
	case yamlSchemaDockerCompose:
		e.extractSectionEntities(path, lines, "services", domainmap.EntityKindStruct, addEnt, addRel)
	case yamlSchemaGHActions:
		e.extractSectionEntities(path, lines, "jobs", domainmap.EntityKindFunc, addEnt, addRel)
	case yamlSchemaAzurePipelines:
		e.extractSectionEntities(path, lines, "jobs", domainmap.EntityKindFunc, addEnt, addRel)
		e.extractSectionEntities(path, lines, "stages", domainmap.EntityKindStruct, addEnt, addRel)
	case yamlSchemaKubernetes:
		e.extractKubernetesEntities(path, lines, addEnt)
	default:
		e.extractGenericTopKeys(path, lines, addEnt)
	}

	return result, nil
}

// extractSectionEntities extracts 2-space-indented keys under sectionKey as entities.
func (e *YAMLFileExtractor) extractSectionEntities(
	path string, lines []string, sectionKey string, kind domainmap.EntityKind,
	addEnt func(string, domainmap.EntityKind, string, int),
	addRel func(string, string, domainmap.RelationKind, float32),
) {
	inSection := false
	currentEntity := ""
	inDependsList := false
	dependsKind := domainmap.RelationKindDepends

	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		lineNum := i + 1

		// Top-level key (no leading space)
		if len(raw) > 0 && raw[0] != ' ' && raw[0] != '\t' {
			if m := yamlTopKeyRE.FindStringSubmatch(raw); m != nil {
				if m[1] == sectionKey {
					inSection = true
				} else {
					inSection = false
					currentEntity = ""
				}
			}
			continue
		}

		if !inSection {
			continue
		}

		// Exactly 2-space indented key → entity name
		if strings.HasPrefix(raw, "  ") && !strings.HasPrefix(raw, "   ") {
			if m := yaml2IndentKeyRE.FindStringSubmatch(raw); m != nil {
				name := m[1]
				if !yamlSkipKeys[name] {
					currentEntity = name
					addEnt(path+"."+name, kind, name, lineNum)
					inDependsList = false
				}
			}
			continue
		}

		// Exactly 4-space indented key → attribute of currentEntity
		if strings.HasPrefix(raw, "    ") && !strings.HasPrefix(raw, "     ") && currentEntity != "" {
			if m := yaml4IndentKeyRE.FindStringSubmatch(raw); m != nil {
				key, val := m[1], strings.TrimSpace(m[2])
				switch key {
				case "depends_on", "needs":
					inDependsList = true
					dependsKind = domainmap.RelationKindDepends
					if val != "" {
						e.parseInlineList(path, currentEntity, val, dependsKind, addRel)
						inDependsList = false
					}
				case "extends":
					inDependsList = true
					dependsKind = domainmap.RelationKindExtends
					if val != "" {
						e.parseInlineList(path, currentEntity, val, dependsKind, addRel)
						inDependsList = false
					}
				default:
					inDependsList = false
				}
			}
			continue
		}

		// List items (6+ spaces or any depth) under depends_on/needs/extends
		if inDependsList && currentEntity != "" {
			if m := yamlListItemRE.FindStringSubmatch(raw); m != nil {
				dep := strings.TrimSpace(m[1])
				if dep != "" && dep != "-" {
					addRel(path+"."+currentEntity, path+"."+dep, dependsKind, 0.8)
				}
			}
		}
	}
}

// parseInlineList handles inline depends_on: [a, b] or extends: job.
func (e *YAMLFileExtractor) parseInlineList(
	path, currentEntity, val string, kind domainmap.RelationKind,
	addRel func(string, string, domainmap.RelationKind, float32),
) {
	if m := yamlInlineListRE.FindStringSubmatch(val); m != nil {
		for _, dep := range strings.Split(m[1], ",") {
			dep = strings.TrimSpace(dep)
			if dep != "" {
				addRel(path+"."+currentEntity, path+"."+dep, kind, 0.8)
			}
		}
	} else if val != "" && val != "{}" {
		addRel(path+"."+currentEntity, path+"."+val, kind, 0.8)
	}
}

// extractKubernetesEntities extracts kind+name pairs from Kubernetes manifests.
func (e *YAMLFileExtractor) extractKubernetesEntities(
	path string, lines []string,
	addEnt func(string, domainmap.EntityKind, string, int),
) {
	var foundKind, foundName string
	inMetadata := false

	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		lineNum := i + 1

		if trimmed == "---" {
			if foundKind != "" && foundName != "" {
				name := foundKind + "/" + foundName
				addEnt(path+"."+name, domainmap.EntityKindStruct, name, lineNum)
			}
			foundKind, foundName, inMetadata = "", "", false
			continue
		}

		if len(raw) > 0 && raw[0] != ' ' && raw[0] != '\t' {
			if m := yamlTopKeyRE.FindStringSubmatch(raw); m != nil {
				switch m[1] {
				case "kind":
					foundKind = strings.TrimSpace(m[2])
				case "metadata":
					inMetadata = true
				default:
					if m[1] != "apiVersion" && m[1] != "spec" && m[1] != "status" {
						inMetadata = false
					}
				}
			}
		} else if inMetadata {
			if m := yaml2IndentKeyRE.FindStringSubmatch(raw); m != nil && m[1] == "name" {
				foundName = strings.TrimSpace(m[2])
			}
		}
	}
	if foundKind != "" && foundName != "" {
		name := foundKind + "/" + foundName
		addEnt(path+"."+name, domainmap.EntityKindStruct, name, len(lines))
	}
}

// extractGenericTopKeys extracts top-level keys as var entities.
func (e *YAMLFileExtractor) extractGenericTopKeys(
	path string, lines []string,
	addEnt func(string, domainmap.EntityKind, string, int),
) {
	for i, raw := range lines {
		if t := strings.TrimSpace(raw); t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if len(raw) == 0 || raw[0] == ' ' || raw[0] == '\t' || raw[0] == '-' {
			continue
		}
		if m := yamlTopKeyRE.FindStringSubmatch(raw); m != nil {
			name := m[1]
			if name != "version" && name != "---" {
				addEnt(path+"."+name, domainmap.EntityKindVar, name, i+1)
			}
		}
	}
}

// YAMLExtractor wraps YAMLFileExtractor as a directory-level domainmap.Extractor.
type YAMLExtractor struct{ fe *YAMLFileExtractor }

// NewYAMLExtractor returns a ready-to-use YAMLExtractor.
func NewYAMLExtractor() *YAMLExtractor { return &YAMLExtractor{fe: NewYAMLFileExtractor()} }

// Extract implements domainmap.Extractor.
func (e *YAMLExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	var combined domainmap.ExtractResult
	err := walkMatchingFiles(ctx, opts.Root, yamlExts, opts.IgnorePatterns, func(path string) error {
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
		return domainmap.ExtractResult{}, fmt.Errorf("yaml extractor: %w", err)
	}
	return combined, nil
}
