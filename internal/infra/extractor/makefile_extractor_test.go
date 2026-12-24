package extractor_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

const testMakefile = `# UKAR build targets
BINARY := dist/ukar-core
GOFLAGS := -mod=mod

.PHONY: build test lint clean

build: ## Build the binary
	go build $(GOFLAGS) -o $(BINARY) ./cmd/ukar-core/...

test: ## Run tests
	go test $(GOFLAGS) ./...

lint:
	golangci-lint run

clean:
	rm -f $(BINARY)

include config/rules.mk
`

func TestMakefileExtractor_ExtractsTargetsAndVars(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(testMakefile), 0o644); err != nil {
		t.Fatal(err)
	}

	ext := extractor.NewMakefileExtractor()
	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{
		Root:        dir,
		WorkspaceID: "test-ws",
	})
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}

	byName := make(map[string]domainmap.EntityKind)
	for _, e := range res.Entities {
		byName[e.Name] = e.Kind
	}

	// Variables
	for _, v := range []string{"BINARY", "GOFLAGS"} {
		if kind, ok := byName[v]; !ok {
			t.Errorf("expected variable %q not found", v)
		} else if kind != domainmap.EntityKindVar {
			t.Errorf("variable %q: got kind %q, want var", v, kind)
		}
	}

	// Phony targets → EntityKindConst
	for _, tgt := range []string{"build", "test", "lint", "clean"} {
		if kind, ok := byName[tgt]; !ok {
			t.Errorf("expected phony target %q not found", tgt)
		} else if kind != domainmap.EntityKindConst {
			t.Errorf("phony target %q: got kind %q, want const", tgt, kind)
		}
	}

	// Include relation
	hasInclude := false
	for _, rel := range res.Relations {
		if rel.To == "config/rules.mk" {
			hasInclude = true
		}
	}
	if !hasInclude {
		t.Error("expected include relation for config/rules.mk not found")
	}
}

func TestMakefileExtractor_DotMkFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "common.mk"), []byte("COMMON_VAR := 1\nall:\n\techo ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ext := extractor.NewMakefileExtractor()
	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: dir, WorkspaceID: "ws"})
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}

	found := false
	for _, e := range res.Entities {
		if e.Name == "COMMON_VAR" {
			found = true
		}
	}
	if !found {
		t.Error("expected COMMON_VAR from common.mk not found")
	}
}

func TestMakefileExtractor_EmptyDir(t *testing.T) {
	ext := extractor.NewMakefileExtractor()
	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: t.TempDir(), WorkspaceID: "ws"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Entities) != 0 {
		t.Errorf("expected 0 entities, got %d", len(res.Entities))
	}
}
