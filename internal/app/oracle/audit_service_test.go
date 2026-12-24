package oracle_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/oracle"
)

func writeGuide(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const validGuide = `title: Card Lifecycle Guide
domain: governance
tags: [kanban, card]
related_tools: [kanban.card-move]
search_phrases:
  - como mover um card de backlog para grooming
  - lifecycle do card no kanban
  - transições de status do card

## card-lifecycle

Card lifecycle defines the statuses a card traverses.
`

const toolsGuideValid = `title: Test Tool Guide
domain: tools
tags: [test]
related_tools: []
search_phrases:
  - how to use test tool
  - test tool example
  - test tool parameters

## test-tool

Overview.

## test-tool-parameters

Params.

## test-tool-example

Example.

## test-tool-errors

Errors.

## test-tool-antipatterns

Antipatterns.
`

const guideNoFrontmatter = `# Just a heading guide

## some-section

Content here.
`

const guideFewPhrases = `title: Sparse Guide
domain: governance
tags: [test]
related_tools: []
search_phrases:
  - only one phrase

## sparse-topic

Content.
`

const guideMissingCanonicalSections = `title: Incomplete Tools Guide
domain: tools
tags: [test]
related_tools: []
search_phrases:
  - phrase one
  - phrase two
  - phrase three

## my-tool

Overview only — missing typed sections.
`

func TestAuditService_ValidGuide(t *testing.T) {
	dir := t.TempDir()
	writeGuide(t, dir, "card-lifecycle.md", validGuide)

	svc := oracle.NewAuditService(dir)
	report, err := svc.Audit()
	if err != nil {
		t.Fatalf("Audit() error: %v", err)
	}
	if report.TotalGuides != 1 {
		t.Errorf("expected 1 guide, got %d", report.TotalGuides)
	}
	if !report.Healthy {
		t.Errorf("expected healthy=true, got violations: %+v", report.Violations)
	}
}

func TestAuditService_ValidToolsGuide(t *testing.T) {
	dir := t.TempDir()
	writeGuide(t, dir, "test-tool.md", toolsGuideValid)

	svc := oracle.NewAuditService(dir)
	report, err := svc.Audit()
	if err != nil {
		t.Fatalf("Audit() error: %v", err)
	}
	if !report.Healthy {
		t.Errorf("expected healthy=true for valid tools guide, violations: %+v", report.Violations)
	}
}

func TestAuditService_NoFrontmatter(t *testing.T) {
	dir := t.TempDir()
	writeGuide(t, dir, "no-fm.md", guideNoFrontmatter)

	svc := oracle.NewAuditService(dir)
	report, err := svc.Audit()
	if err != nil {
		t.Fatalf("Audit() error: %v", err)
	}
	if report.Healthy {
		t.Error("expected healthy=false for guide without frontmatter")
	}
	hasTitle := false
	for _, v := range report.Violations {
		if v.ViolationType == oracle.ViolationMissingFrontmatter && v.Detail == "title missing" {
			hasTitle = true
		}
	}
	if !hasTitle {
		t.Errorf("expected missing_frontmatter for title, got: %+v", report.Violations)
	}
}

func TestAuditService_FewSearchPhrases(t *testing.T) {
	dir := t.TempDir()
	writeGuide(t, dir, "sparse.md", guideFewPhrases)

	svc := oracle.NewAuditService(dir)
	report, err := svc.Audit()
	if err != nil {
		t.Fatalf("Audit() error: %v", err)
	}
	if report.Healthy {
		t.Error("expected healthy=false for guide with < 3 search_phrases")
	}
	found := false
	for _, v := range report.Violations {
		if v.ViolationType == oracle.ViolationFewSearchPhrases {
			found = true
		}
	}
	if !found {
		t.Errorf("expected few_search_phrases violation, got: %+v", report.Violations)
	}
}

func TestAuditService_MissingCanonicalSections(t *testing.T) {
	dir := t.TempDir()
	writeGuide(t, dir, "incomplete.md", guideMissingCanonicalSections)

	svc := oracle.NewAuditService(dir)
	report, err := svc.Audit()
	if err != nil {
		t.Fatalf("Audit() error: %v", err)
	}
	if report.Healthy {
		t.Error("expected healthy=false for domain=tools guide missing canonical sections")
	}
	missing := 0
	for _, v := range report.Violations {
		if v.ViolationType == oracle.ViolationMissingSection {
			missing++
		}
	}
	if missing != 4 {
		t.Errorf("expected 4 missing_section violations (parameters/example/errors/antipatterns), got %d: %+v", missing, report.Violations)
	}
}

func TestAuditService_EmptyDir(t *testing.T) {
	dir := t.TempDir()
	svc := oracle.NewAuditService(dir)
	report, err := svc.Audit()
	if err != nil {
		t.Fatalf("Audit() error: %v", err)
	}
	if !report.Healthy {
		t.Error("empty dir should be healthy")
	}
	if report.TotalGuides != 0 {
		t.Errorf("expected 0 guides, got %d", report.TotalGuides)
	}
}

func TestAuditService_ViolationCount(t *testing.T) {
	dir := t.TempDir()
	writeGuide(t, dir, "valid.md", validGuide)
	writeGuide(t, dir, "sparse.md", guideFewPhrases)

	svc := oracle.NewAuditService(dir)
	report, err := svc.Audit()
	if err != nil {
		t.Fatalf("Audit() error: %v", err)
	}
	if report.TotalGuides != 2 {
		t.Errorf("expected 2 guides, got %d", report.TotalGuides)
	}
	if report.ViolationCount != len(report.Violations) {
		t.Errorf("ViolationCount=%d does not match len(Violations)=%d", report.ViolationCount, len(report.Violations))
	}
}
