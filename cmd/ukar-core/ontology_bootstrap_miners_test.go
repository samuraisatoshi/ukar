package main

import (
	"os"
	"path/filepath"
	"testing"

	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

func TestScanADRsAndFormalSpecs(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(rel, body string) {
		t.Helper()
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("docs/Decisions.md", "# Decisions\n\n## ADR-001 — Use Postgres\nDurable state in Postgres.\n\n## ADR-002 — Old flow (superseded by ADR-003)\nLegacy note.\n")
	mustWrite("docs/adr/003-http-mcp.md", "# ADR-003: Streamable HTTP MCP\nServe MCP natively from Go.\n")
	mustWrite("spec/ontology_closed_loop.spock", "// Closed-loop ontology state machine.\n// Verifies drift gating.\n")
	mustWrite("specs/ignored/states/dump.tla", "// must be skipped\n")
	mustWrite("specs/foo_TTrace_123.tla", "// must be skipped\n")

	adrs := scanADRs(root)
	if len(adrs) != 3 {
		t.Fatalf("expected 3 ADRs, got %d: %+v", len(adrs), adrs)
	}
	if adrs[0].ID != "ADR-001" || adrs[0].Metadata["file"] != "docs/Decisions.md" {
		t.Fatalf("unexpected first ADR: %+v", adrs[0])
	}
	if adrs[1].Status != ontodomain.StatusDeprecated {
		t.Fatalf("superseded ADR must be deprecated, got %+v", adrs[1])
	}

	specs := scanFormalSpecs(root)
	if len(specs) != 1 {
		t.Fatalf("expected 1 formal spec (skipping states and TTrace), got %d: %+v", len(specs), specs)
	}
	if specs[0].Metadata["file"] != "spec/ontology_closed_loop.spock" {
		t.Fatalf("unexpected spec file: %+v", specs[0])
	}
}

func TestDeriveModuleKey(t *testing.T) {
	cases := map[string]string{
		"internal/domain/ontology/tbox.go": "internal/domain/ontology",
		"cmd/ukar-core/main.go":            "cmd/ukar-core",
		"ukar-mcp/src/tools/ontology.ts":   "ukar-mcp/src",
		"main.go":                          "",
	}
	for in, want := range cases {
		if got := deriveModuleKey(in); got != want {
			t.Errorf("deriveModuleKey(%q) = %q, want %q", in, got, want)
		}
	}
}
