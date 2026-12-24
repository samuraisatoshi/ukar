package depapp

import (
	"os"
	"path/filepath"
	"testing"
)

func newGuard() *ProjectGuard {
	return NewProjectGuard(NewGraphBuilder())
}

func TestProjectGuard_MissingManifest(t *testing.T) {
	dir := t.TempDir()

	violations, err := newGuard().Check(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(violations) != 1 {
		t.Fatalf("violations = %d, want 1", len(violations))
	}
	if !violations[0].Fatal {
		t.Errorf("violation should be fatal")
	}
	if violations[0].Rule != "missing-manifest" {
		t.Errorf("rule = %q, want missing-manifest", violations[0].Rule)
	}
}

func TestProjectGuard_Clean(t *testing.T) {
	dir := writeWorkspace(t, map[string]string{
		"deploy.ukar.yaml": `
services:
  - name: api
    attributes:
      image: gcr.io/proj/api:latest
serviceAccounts:
  - name: api-sa
    attributes:
      display_name: API Service Account
`,
	})

	violations, err := newGuard().Check(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("violations = %v, want none", violations)
	}
}

func TestProjectGuard_MissingImage(t *testing.T) {
	dir := t.TempDir()
	content := `
services:
  - name: api
    attributes:
      region: us-central1
`
	if err := os.WriteFile(filepath.Join(dir, "deploy.ukar.yaml"), []byte(content), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}

	violations, err := newGuard().Check(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var fatalCount int
	for _, v := range violations {
		if v.Fatal && v.Rule == "missing-required-attr" {
			fatalCount++
		}
	}
	if fatalCount != 1 {
		t.Fatalf("fatal missing-required-attr violations = %d, want 1; got %v", fatalCount, violations)
	}
}
