// Package oracle — audit_service.go
// AuditService validates oracle guide files against the vector-search-first
// schema defined in CD-1068. It produces a structured violation report used
// by the oracle.audit MCP tool (CD-1062).
package oracle

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// validDomains is the set of recognised domain values in oracle frontmatter.
var validDomains = map[string]bool{
	"tools": true, "governance": true, "workflows": true,
	"patterns": true, "errors": true,
}

// slugRE matches valid H2 section slugs: all-lowercase, digits, hyphens, optional dots.
var slugRE = regexp.MustCompile(`^[a-z][a-z0-9\-]*(\.[a-z][a-z0-9\-]*)*$`)

// canonicalSuffixes are the typed section suffixes required for domain=tools guides.
var canonicalSuffixes = []string{"-parameters", "-example", "-errors", "-antipatterns"}

// ViolationType identifies the category of a guide violation.
type ViolationType string

const (
	ViolationMissingFrontmatter ViolationType = "missing_frontmatter"
	ViolationInvalidDomain      ViolationType = "invalid_domain"
	ViolationEmptySearchPhrases ViolationType = "empty_search_phrases"
	ViolationFewSearchPhrases   ViolationType = "few_search_phrases"
	ViolationMissingSection     ViolationType = "missing_section"
	ViolationInvalidSlug        ViolationType = "invalid_slug"
)

// Violation describes a single schema conformance issue in a guide file.
type Violation struct {
	File          string        `json:"file"`
	Section       string        `json:"section,omitempty"`
	ViolationType ViolationType `json:"violation_type"`
	Detail        string        `json:"detail"`
	Line          int           `json:"line"`
}

// AuditReport is the structured output of an audit run.
type AuditReport struct {
	Healthy        bool        `json:"healthy"`
	TotalGuides    int         `json:"total_guides"`
	ViolationCount int         `json:"violation_count"`
	Violations     []Violation `json:"violations"`
}

// AuditService scans oracle guide files and reports schema violations.
type AuditService struct {
	guidesDir string
}

// NewAuditService returns an AuditService targeting guidesDir.
// If guidesDir is empty, it falls back to $UKAR_ORACLE_GUIDES_PATH or
// docs/oracle-guides/ relative to the working directory.
func NewAuditService(guidesDir string) *AuditService {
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
	return &AuditService{guidesDir: guidesDir}
}

// Audit scans all .md files in guidesDir and returns a consolidated report.
func (s *AuditService) Audit() (AuditReport, error) {
	entries, err := os.ReadDir(s.guidesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return AuditReport{Healthy: true, Violations: []Violation{}}, nil
		}
		return AuditReport{}, err
	}

	var violations []Violation
	total := 0

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(s.guidesDir, e.Name()))
		if readErr != nil {
			continue
		}
		total++
		violations = append(violations, auditGuide(e.Name(), string(data))...)
	}

	report := AuditReport{
		Healthy:        len(violations) == 0,
		TotalGuides:    total,
		ViolationCount: len(violations),
		Violations:     violations,
	}
	if report.Violations == nil {
		report.Violations = []Violation{}
	}
	return report, nil
}

// auditGuide validates a single guide and returns its violations.
func auditGuide(filename, text string) []Violation {
	var out []Violation
	lines := strings.Split(text, "\n")

	fm, bodyLines := parseFrontmatter(lines)

	// Frontmatter validations.
	if fm.title == "" {
		out = append(out, Violation{File: filename, ViolationType: ViolationMissingFrontmatter, Detail: "title missing", Line: 0})
	}
	if fm.domain == "" {
		out = append(out, Violation{File: filename, ViolationType: ViolationMissingFrontmatter, Detail: "domain missing", Line: 0})
	} else if !validDomains[fm.domain] {
		out = append(out, Violation{File: filename, ViolationType: ViolationInvalidDomain, Detail: "domain=" + fm.domain + " not in valid set", Line: 0})
	}
	if len(fm.searchPhrases) == 0 {
		out = append(out, Violation{File: filename, ViolationType: ViolationEmptySearchPhrases, Detail: "search_phrases missing", Line: 0})
	} else if len(fm.searchPhrases) < 3 {
		out = append(out, Violation{File: filename, ViolationType: ViolationFewSearchPhrases, Detail: "search_phrases < 3 entries", Line: 0})
	}

	// Collect H2 slugs from body.
	slugs := collectSlugs(bodyLines)

	// Slug format validation.
	for slug, lineNo := range slugs {
		if !slugRE.MatchString(slug) {
			out = append(out, Violation{File: filename, Section: slug, ViolationType: ViolationInvalidSlug, Detail: "slug does not match ^[a-z][a-z0-9-.]*$", Line: lineNo})
		}
	}

	// Canonical section check for domain=tools.
	if fm.domain == "tools" {
		out = append(out, checkCanonicalSections(filename, slugs)...)
	}

	return out
}

// checkCanonicalSections verifies that each tool in the guide has the 4 typed
// sections (-parameters, -example, -errors, -antipatterns).
func checkCanonicalSections(filename string, slugs map[string]int) []Violation {
	var out []Violation
	// Collect overview tool names (slugs without a canonical suffix).
	toolNames := map[string]bool{}
	for slug := range slugs {
		if isOverviewSlug(slug) {
			toolNames[slug] = true
		}
	}
	for toolName := range toolNames {
		for _, suffix := range canonicalSuffixes {
			typedSlug := toolName + suffix
			if _, ok := slugs[typedSlug]; !ok {
				out = append(out, Violation{
					File:          filename,
					Section:       toolName,
					ViolationType: ViolationMissingSection,
					Detail:        "section " + typedSlug + " not found",
					Line:          0,
				})
			}
		}
	}
	return out
}

// isOverviewSlug returns true when slug has no canonical typed suffix.
func isOverviewSlug(slug string) bool {
	for _, suffix := range canonicalSuffixes {
		if strings.HasSuffix(slug, suffix) {
			return false
		}
	}
	return true
}

// collectSlugs returns all H2 slug → line-number pairs from body lines.
func collectSlugs(lines []string) map[string]int {
	slugs := make(map[string]int)
	for i, line := range lines {
		if strings.HasPrefix(line, "## ") {
			slug := strings.TrimPrefix(line, "## ")
			slug = strings.TrimSpace(slug)
			if slug != "" {
				slugs[slug] = i + 1
			}
		}
	}
	return slugs
}

// auditFrontmatter holds the parsed values needed for audit validation.
type auditFrontmatter struct {
	title         string
	domain        string
	searchPhrases []string
}

// parseFrontmatter is a lightweight parser for the oracle guide raw-KV frontmatter.
// It mirrors the logic in OracleChunker but is self-contained within this package.
func parseFrontmatter(lines []string) (auditFrontmatter, []string) {
	var fm auditFrontmatter
	i := 0

	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	if i >= len(lines) || strings.HasPrefix(lines[i], "#") {
		return fm, lines[i:]
	}

	inPhrases := false

	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(line, "#") {
			break
		}
		if trimmed == "" {
			if !inPhrases {
				i++
				break
			}
			i++
			continue
		}

		if inPhrases && strings.HasPrefix(trimmed, "-") {
			phrase := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
			if phrase != "" {
				fm.searchPhrases = append(fm.searchPhrases, phrase)
			}
			i++
			continue
		}

		if idx := strings.Index(trimmed, ":"); idx > 0 {
			key := strings.TrimSpace(trimmed[:idx])
			val := strings.TrimSpace(trimmed[idx+1:])
			inPhrases = false
			switch key {
			case "title":
				fm.title = val
			case "domain":
				fm.domain = val
			case "search_phrases":
				inPhrases = true
				_ = val
			}
		}
		i++
	}

	return fm, lines[i:]
}
