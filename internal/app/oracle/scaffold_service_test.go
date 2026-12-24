package oracle_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/oracle"
)

func TestScaffoldService_ToolsDomain(t *testing.T) {
	dir := t.TempDir()
	svc := oracle.NewScaffoldService(dir)

	res, err := svc.Scaffold(oracle.ScaffoldRequest{Name: "my-tool", Domain: "tools"})
	if err != nil {
		t.Fatalf("Scaffold() error: %v", err)
	}
	if res.Slug != "my-tool" {
		t.Errorf("expected slug=my-tool, got %q", res.Slug)
	}

	content, _ := os.ReadFile(filepath.Join(dir, "my-tool.md"))
	text := string(content)

	for _, want := range []string{
		"domain: tools",
		"search_phrases:",
		"## my-tool\n",
		"## my-tool-parameters\n",
		"## my-tool-example\n",
		"## my-tool-errors\n",
		"## my-tool-antipatterns\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("generated file missing %q", want)
		}
	}
}

func TestScaffoldService_AuditClean(t *testing.T) {
	dir := t.TempDir()
	svc := oracle.NewScaffoldService(dir)
	auditSvc := oracle.NewAuditService(dir)

	_, err := svc.Scaffold(oracle.ScaffoldRequest{Name: "test-scaffold", Domain: "tools"})
	if err != nil {
		t.Fatalf("Scaffold() error: %v", err)
	}

	report, err := auditSvc.Audit()
	if err != nil {
		t.Fatalf("Audit() error: %v", err)
	}
	if !report.Healthy {
		t.Errorf("generated guide has audit violations: %+v", report.Violations)
	}
}

func TestScaffoldService_AlreadyExists(t *testing.T) {
	dir := t.TempDir()
	svc := oracle.NewScaffoldService(dir)

	if _, err := svc.Scaffold(oracle.ScaffoldRequest{Name: "dupe", Domain: "tools"}); err != nil {
		t.Fatalf("first scaffold error: %v", err)
	}
	_, err := svc.Scaffold(oracle.ScaffoldRequest{Name: "dupe", Domain: "tools"})
	if !errors.Is(err, oracle.ErrAlreadyExists) {
		t.Errorf("expected ErrAlreadyExists, got %v", err)
	}
}

func TestScaffoldService_InvalidName(t *testing.T) {
	dir := t.TempDir()
	svc := oracle.NewScaffoldService(dir)

	for _, bad := range []string{"", "My-Tool", "tool name", "UPPER", "-bad"} {
		_, err := svc.Scaffold(oracle.ScaffoldRequest{Name: bad, Domain: "tools"})
		if err == nil {
			t.Errorf("expected error for name %q, got nil", bad)
		}
	}
}

func TestScaffoldService_InvalidDomain(t *testing.T) {
	dir := t.TempDir()
	svc := oracle.NewScaffoldService(dir)

	_, err := svc.Scaffold(oracle.ScaffoldRequest{Name: "my-tool", Domain: "unknown"})
	if err == nil {
		t.Error("expected error for invalid domain, got nil")
	}
}

func TestScaffoldService_DefaultDomainTools(t *testing.T) {
	dir := t.TempDir()
	svc := oracle.NewScaffoldService(dir)

	res, err := svc.Scaffold(oracle.ScaffoldRequest{Name: "no-domain-tool"})
	if err != nil {
		t.Fatalf("Scaffold() error: %v", err)
	}
	if res.Domain != "tools" {
		t.Errorf("expected default domain=tools, got %q", res.Domain)
	}
}

func TestScaffoldService_GovernanceDomain(t *testing.T) {
	dir := t.TempDir()
	svc := oracle.NewScaffoldService(dir)
	auditSvc := oracle.NewAuditService(dir)

	_, err := svc.Scaffold(oracle.ScaffoldRequest{Name: "card-lifecycle-rule", Domain: "governance"})
	if err != nil {
		t.Fatalf("Scaffold() error: %v", err)
	}

	report, err := auditSvc.Audit()
	if err != nil {
		t.Fatalf("Audit() error: %v", err)
	}
	if !report.Healthy {
		t.Errorf("governance guide has audit violations: %+v", report.Violations)
	}
}

func TestScaffoldService_AllDomainsAuditClean(t *testing.T) {
	domains := []string{"tools", "governance", "workflows", "patterns", "errors"}
	for _, domain := range domains {
		t.Run(domain, func(t *testing.T) {
			dir := t.TempDir()
			svc := oracle.NewScaffoldService(dir)
			auditSvc := oracle.NewAuditService(dir)

			_, err := svc.Scaffold(oracle.ScaffoldRequest{Name: "test-guide", Domain: domain})
			if err != nil {
				t.Fatalf("Scaffold(%s) error: %v", domain, err)
			}

			report, err := auditSvc.Audit()
			if err != nil {
				t.Fatalf("Audit() error: %v", err)
			}
			if !report.Healthy {
				t.Errorf("domain=%s guide has violations: %+v", domain, report.Violations)
			}
		})
	}
}

func TestScaffoldService_DescriptionAsTitle(t *testing.T) {
	dir := t.TempDir()
	svc := oracle.NewScaffoldService(dir)

	_, err := svc.Scaffold(oracle.ScaffoldRequest{
		Name:        "my-tool",
		Domain:      "tools",
		Description: "My Custom Tool Title",
	})
	if err != nil {
		t.Fatalf("Scaffold() error: %v", err)
	}

	content, _ := os.ReadFile(filepath.Join(dir, "my-tool.md"))
	if !strings.Contains(string(content), "title: My Custom Tool Title") {
		t.Error("expected description to be used as title")
	}
}
