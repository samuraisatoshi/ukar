// Package oracle — scaffold_service.go
// ScaffoldService generates new oracle guide files from domain-specific templates,
// ensuring every file produced is immediately compliant with the vector-search-first
// schema validated by AuditService (CD-1062).
package oracle

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ErrAlreadyExists is returned when the target guide file already exists.
var ErrAlreadyExists = errors.New("guide already exists")

// validNameRE enforces that scaffold names produce valid H2 slugs.
var validNameRE = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)*$`)

// ScaffoldRequest carries the parameters for a scaffold invocation.
type ScaffoldRequest struct {
	Name        string `json:"name"`
	Domain      string `json:"domain,omitempty"`
	Description string `json:"description,omitempty"`
}

// ScaffoldResult is the success payload returned to the caller.
type ScaffoldResult struct {
	Path   string `json:"path"`
	Domain string `json:"domain"`
	Slug   string `json:"slug"`
}

// ScaffoldService creates oracle guide files from canonical templates.
type ScaffoldService struct {
	guidesDir string
}

// NewScaffoldService returns a ScaffoldService targeting guidesDir.
// Falls back to $UKAR_ORACLE_GUIDES_PATH or docs/oracle-guides/ (cwd).
func NewScaffoldService(guidesDir string) *ScaffoldService {
	if guidesDir == "" {
		guidesDir = os.Getenv("UKAR_ORACLE_GUIDES_PATH")
	}
	if guidesDir == "" {
		if root := os.Getenv("REPO_ROOT"); root != "" {
			guidesDir = filepath.Join(root, "docs", "oracle-guides")
		}
	}
	if guidesDir == "" {
		wd, _ := os.Getwd()
		guidesDir = filepath.Join(wd, "docs", "oracle-guides")
	}
	return &ScaffoldService{guidesDir: guidesDir}
}

// Scaffold creates a new guide file. Returns ErrAlreadyExists if the file exists.
// The generated file is guaranteed to pass oracle.audit with no violations.
func (s *ScaffoldService) Scaffold(req ScaffoldRequest) (ScaffoldResult, error) {
	if req.Name == "" {
		return ScaffoldResult{}, fmt.Errorf("name is required")
	}
	if !validNameRE.MatchString(req.Name) {
		return ScaffoldResult{}, fmt.Errorf("name %q must match ^[a-z][a-z0-9-]*(\\.[a-z][a-z0-9-]*)*$", req.Name)
	}
	if req.Domain == "" {
		req.Domain = "tools"
	}
	if !validDomains[req.Domain] {
		return ScaffoldResult{}, fmt.Errorf("domain %q not in valid set: tools, governance, workflows, patterns, errors", req.Domain)
	}

	path := filepath.Join(s.guidesDir, req.Name+".md")
	if _, err := os.Stat(path); err == nil {
		return ScaffoldResult{}, ErrAlreadyExists
	}

	content := buildGuideContent(req)

	if err := os.MkdirAll(s.guidesDir, 0o755); err != nil {
		return ScaffoldResult{}, fmt.Errorf("create guides dir: %w", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return ScaffoldResult{}, fmt.Errorf("write guide: %w", err)
	}
	return ScaffoldResult{Path: path, Domain: req.Domain, Slug: req.Name}, nil
}

// buildGuideContent constructs the full markdown content for a new guide.
func buildGuideContent(req ScaffoldRequest) string {
	title := req.Name
	if req.Description != "" {
		title = req.Description
	}

	sectionFn, ok := sectionBuilders[req.Domain]
	if !ok {
		sectionFn = governanceSections
	}

	var sb strings.Builder
	sb.WriteString("title: " + title + "\n")
	sb.WriteString("domain: " + req.Domain + "\n")
	sb.WriteString("tags: []\n")
	sb.WriteString("related_tools: []\n")
	sb.WriteString("search_phrases:\n")
	sb.WriteString("  - TODO: describe what you are looking for — phrase 1\n")
	sb.WriteString("  - TODO: alternate phrasing or common question — phrase 2\n")
	sb.WriteString("  - TODO: concrete use case or error scenario — phrase 3\n")
	sb.WriteString("\n")
	sb.WriteString(sectionFn(req.Name))
	return sb.String()
}

// sectionBuilders maps each domain to its section-generation function.
var sectionBuilders = map[string]func(string) string{
	"tools":      toolsSections,
	"governance": governanceSections,
	"workflows":  workflowsSections,
	"patterns":   patternsSections,
	"errors":     errorsSections,
}

func toolsSections(name string) string {
	var sb strings.Builder
	sb.WriteString("## " + name + "\n\n")
	sb.WriteString("TODO: Concise overview — what this tool does and when to use it.\n\n")
	sb.WriteString("## " + name + "-parameters\n\n")
	sb.WriteString("TODO: List each parameter with type, required/optional, and description.\n\n")
	sb.WriteString("## " + name + "-example\n\n")
	sb.WriteString("TODO: Representative invocation with realistic parameter values.\n\n")
	sb.WriteString("## " + name + "-errors\n\n")
	sb.WriteString("TODO: Common error codes or messages and how to resolve them.\n\n")
	sb.WriteString("## " + name + "-antipatterns\n\n")
	sb.WriteString("TODO: What NOT to do — common misuses and their consequences.\n")
	return sb.String()
}

func governanceSections(name string) string {
	var sb strings.Builder
	sb.WriteString("## " + name + "\n\n")
	sb.WriteString("TODO: Describe this governance rule, constraint, or concept.\n\n")
	sb.WriteString("## " + name + "-rationale\n\n")
	sb.WriteString("TODO: Explain why this rule exists and the problem it prevents.\n\n")
	sb.WriteString("## " + name + "-examples\n\n")
	sb.WriteString("TODO: Concrete examples of compliant and non-compliant behavior.\n")
	return sb.String()
}

func workflowsSections(name string) string {
	var sb strings.Builder
	sb.WriteString("## " + name + "\n\n")
	sb.WriteString("TODO: Describe the workflow and its purpose.\n\n")
	sb.WriteString("## " + name + "-steps\n\n")
	sb.WriteString("TODO: List each step in order with the tools invoked.\n\n")
	sb.WriteString("## " + name + "-examples\n\n")
	sb.WriteString("TODO: Concrete end-to-end execution trace.\n")
	return sb.String()
}

func patternsSections(name string) string {
	var sb strings.Builder
	sb.WriteString("## " + name + "\n\n")
	sb.WriteString("TODO: Describe this pattern and the problem it solves.\n\n")
	sb.WriteString("## " + name + "-implementation\n\n")
	sb.WriteString("TODO: Step-by-step implementation instructions.\n\n")
	sb.WriteString("## " + name + "-tradeoffs\n\n")
	sb.WriteString("TODO: Tradeoffs and when NOT to apply this pattern.\n")
	return sb.String()
}

func errorsSections(name string) string {
	var sb strings.Builder
	sb.WriteString("## " + name + "\n\n")
	sb.WriteString("TODO: Describe this error, when it occurs, and its root cause.\n\n")
	sb.WriteString("## " + name + "-resolution\n\n")
	sb.WriteString("TODO: Step-by-step resolution instructions.\n\n")
	sb.WriteString("## " + name + "-prevention\n\n")
	sb.WriteString("TODO: How to prevent this error from occurring.\n")
	return sb.String()
}
