// Package prompts — registry.go
// Registry loads system/user prompts from .prompt files embedded at build time
// (//go:embed) or from a filesystem override (PROMPTS_DIR env var) for dev mode.
//
// .prompt file format:
//
//	SYSTEM: optional prefix line — rest is system prompt
//	---
//	USER: optional prefix line — rest is user prompt template
//
// The "---" delimiter on its own line separates system from user.
// Both sections support Go text/template syntax: {{.VarName}}.
//
// registry.yaml format:
//
//	prompts:
//	  - key: reflexion/producer
//	    description: "Ollama producer prompt"
//	    path: reflexion/producer.prompt
//	    vars: [Question, Context]
package prompts

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"gopkg.in/yaml.v3"
)

// PromptDef is a loaded prompt with raw system and user text.
type PromptDef struct {
	Key         string
	Description string
	Vars        []string
	System      string // raw system prompt (pre-template)
	User        string // raw user prompt (pre-template)
}

// RenderedPrompt is the result of Render — templates applied.
type RenderedPrompt struct {
	System string
	User   string
}

// Registry holds all loaded prompts and provides Get/Render.
type Registry struct {
	defs map[string]*PromptDef
}

//go:embed all:data
var embeddedFS embed.FS

// DefaultRegistry is the package-level registry loaded at init time.
// It prefers PROMPTS_DIR (filesystem) over the embedded FS.
var DefaultRegistry = mustLoad()

func mustLoad() *Registry {
	r, err := Load()
	if err != nil {
		slog.Warn("prompts: failed to load registry — all prompts unavailable", "err", err)
		return &Registry{defs: make(map[string]*PromptDef)}
	}
	return r
}

// Load builds a Registry. If PROMPTS_DIR is set, reads prompt files from the
// filesystem (dev mode — edit without rebuild); otherwise uses embedded FS.
// The embedded root is internal/domain/prompts/data/.
func Load() (*Registry, error) {
	var fsys fs.FS
	if dir := os.Getenv("PROMPTS_DIR"); dir != "" {
		fsys = os.DirFS(dir)
	} else {
		sub, err := fs.Sub(embeddedFS, "data")
		if err != nil {
			return nil, fmt.Errorf("prompts: embedded data/ not found: %w", err)
		}
		fsys = sub
	}
	return loadFromFS(fsys)
}

// registryYAML mirrors the structure of registry.yaml.
type registryYAML struct {
	Prompts []struct {
		Key         string   `yaml:"key"`
		Description string   `yaml:"description"`
		Path        string   `yaml:"path"`
		Vars        []string `yaml:"vars"`
	} `yaml:"prompts"`
}

func loadFromFS(fsys fs.FS) (*Registry, error) {
	raw, err := fs.ReadFile(fsys, "registry.yaml")
	if err != nil {
		return nil, fmt.Errorf("prompts: registry.yaml not found: %w", err)
	}
	var reg registryYAML
	if err := yaml.Unmarshal(raw, &reg); err != nil {
		return nil, fmt.Errorf("prompts: parse registry.yaml: %w", err)
	}

	defs := make(map[string]*PromptDef, len(reg.Prompts))
	for _, entry := range reg.Prompts {
		content, err := fs.ReadFile(fsys, filepath.ToSlash(entry.Path))
		if err != nil {
			return nil, fmt.Errorf("prompts: read %q: %w", entry.Path, err)
		}
		system, user := parsePromptFile(string(content))
		defs[entry.Key] = &PromptDef{
			Key:         entry.Key,
			Description: entry.Description,
			Vars:        entry.Vars,
			System:      system,
			User:        user,
		}
	}
	return &Registry{defs: defs}, nil
}

// parsePromptFile splits content on the first "---" delimiter line.
// Text before the delimiter → system; text after → user.
// Strips optional "SYSTEM:" / "USER:" prefix from first content line.
func parsePromptFile(content string) (system, user string) {
	lines := strings.Split(content, "\n")
	delimIdx := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "---" {
			delimIdx = i
			break
		}
	}

	var sysLines, userLines []string
	if delimIdx < 0 {
		sysLines = lines
	} else {
		sysLines = lines[:delimIdx]
		userLines = lines[delimIdx+1:]
	}

	system = cleanSection(sysLines, "SYSTEM:")
	user = cleanSection(userLines, "USER:")
	return
}

// cleanSection trims the optional prefix tag from the first non-empty line
// and trims leading/trailing whitespace from the whole section.
func cleanSection(lines []string, prefix string) string {
	text := strings.TrimSpace(strings.Join(lines, "\n"))
	if after, ok := strings.CutPrefix(text, prefix); ok {
		text = strings.TrimSpace(after)
	}
	return text
}

// Get returns the PromptDef for key. Returns an error when key is not registered.
func (r *Registry) Get(key string) (*PromptDef, error) {
	def, ok := r.defs[key]
	if !ok {
		return nil, fmt.Errorf("prompts: key %q not found", key)
	}
	return def, nil
}

// Render applies Go template vars to system and user prompts for key.
func (r *Registry) Render(key string, vars map[string]any) (RenderedPrompt, error) {
	def, err := r.Get(key)
	if err != nil {
		return RenderedPrompt{}, err
	}

	sys, err := renderTemplate(key+":system", def.System, vars)
	if err != nil {
		return RenderedPrompt{}, fmt.Errorf("prompts: render system for %q: %w", key, err)
	}
	usr, err := renderTemplate(key+":user", def.User, vars)
	if err != nil {
		return RenderedPrompt{}, fmt.Errorf("prompts: render user for %q: %w", key, err)
	}
	return RenderedPrompt{System: sys, User: usr}, nil
}

// Keys returns all registered prompt keys.
func (r *Registry) Keys() []string {
	keys := make([]string, 0, len(r.defs))
	for k := range r.defs {
		keys = append(keys, k)
	}
	return keys
}

func renderTemplate(name, text string, vars map[string]any) (string, error) {
	if text == "" || !strings.Contains(text, "{{") {
		return text, nil
	}
	t, err := template.New(name).Parse(text)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, vars); err != nil {
		return "", err
	}
	return buf.String(), nil
}
