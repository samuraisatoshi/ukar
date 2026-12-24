package extractor

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

func TestFileOntologyTagScanner_PolyglotFixtures(t *testing.T) {
	root := t.TempDir()
	fixtures := []struct {
		rel      string
		content  string
		entities []domainmap.CodeEntity
		wantID   string
		wantKind domainmap.OntologyTagKind
		wantFQN  string
	}{
		{
			rel: "main.go",
			content: "package main\n\n// @rule BR-GO-01 Validate Go input\nfunc Run() {\n}\n",
			entities: []domainmap.CodeEntity{
				{FQN: "main.Run", Kind: domainmap.EntityKindFunc, Name: "Run", File: "main.go", Line: 4, EndLine: 5},
			},
			wantID: "BR-GO-01", wantKind: domainmap.TagRule, wantFQN: "main.Run",
		},
		{
			rel: "app.ts",
			content: "export class Auth {\n  // @invariant INV-TS-01 Session expires\n  check(): boolean { return true; }\n}\n",
			entities: []domainmap.CodeEntity{
				{FQN: "app.Auth", Kind: domainmap.EntityKindStruct, Name: "Auth", File: "app.ts", Line: 1, EndLine: 4},
				{FQN: "app.Auth.check", Kind: domainmap.EntityKindMethod, Name: "check", File: "app.ts", Line: 3, EndLine: 3},
			},
			wantID: "INV-TS-01", wantKind: domainmap.TagInvariant, wantFQN: "app.Auth.check",
		},
		{
			rel: "worker.py",
			content: "# @capability CAP-PY-01 Async queue worker\ndef process():\n    pass\n",
			entities: []domainmap.CodeEntity{
				{FQN: "worker.process", Kind: domainmap.EntityKindFunc, Name: "process", File: "worker.py", Line: 2, EndLine: 3},
			},
			wantID: "CAP-PY-01", wantKind: domainmap.TagCapability, wantFQN: "worker.process",
		},
		{
			rel: "Service.java",
			content: "public class Service {\n  /** @decision DEC-JAVA-01 Use constructor injection */\n  public void handle() {\n  }\n}\n",
			entities: []domainmap.CodeEntity{
				{FQN: "Service", Kind: domainmap.EntityKindStruct, Name: "Service", File: "Service.java", Line: 1, EndLine: 5},
				{FQN: "Service.handle", Kind: domainmap.EntityKindMethod, Name: "handle", File: "Service.java", Line: 3, EndLine: 4},
			},
			wantID: "DEC-JAVA-01", wantKind: domainmap.TagDecision, wantFQN: "Service.handle",
		},
		{
			rel: "lib.rs",
			content: "/// @rule BR-RS-01 Zero-copy slice\npub fn parse() {\n}\n",
			entities: []domainmap.CodeEntity{
				{FQN: "lib::parse", Kind: domainmap.EntityKindFunc, Name: "parse", File: "lib.rs", Line: 2, EndLine: 3},
			},
			wantID: "BR-RS-01", wantKind: domainmap.TagRule, wantFQN: "lib::parse",
		},
		{
			rel: "ledger.c",
			content: "/* @invariant INV-C-01 Buffer bounds */\nint verify(int x) {\n  return x > 0;\n}\n",
			entities: []domainmap.CodeEntity{
				{FQN: "ledger.verify", Kind: domainmap.EntityKindFunc, Name: "verify", File: "ledger.c", Line: 2, EndLine: 4},
			},
			wantID: "INV-C-01", wantKind: domainmap.TagInvariant, wantFQN: "ledger.verify",
		},
	}

	var allEntities []domainmap.CodeEntity
	for _, fx := range fixtures {
		p := filepath.Join(root, fx.rel)
		if err := os.WriteFile(p, []byte(fx.content), 0o600); err != nil {
			t.Fatalf("write fixture %s: %v", fx.rel, err)
		}
		allEntities = append(allEntities, fx.entities...)
	}

	tags, err := NewFileOntologyTagScanner().ScanScope(context.Background(), root, allEntities)
	if err != nil {
		t.Fatalf("ScanScope: %v", err)
	}
	if len(tags) != len(fixtures) {
		t.Fatalf("expected %d tags across 6 languages, got %d: %+v", len(fixtures), len(tags), tags)
	}

	byID := map[string]domainmap.OntologyTag{}
	for _, tag := range tags {
		byID[tag.ID] = tag
	}
	for _, fx := range fixtures {
		got, ok := byID[fx.wantID]
		if !ok {
			t.Fatalf("missing tag %s", fx.wantID)
		}
		if got.Kind != fx.wantKind || got.EntityFQN != fx.wantFQN || got.Evidence == "" {
			t.Errorf("fixture %s: got %+v, want kind=%s fqn=%s", fx.rel, got, fx.wantKind, fx.wantFQN)
		}
	}
}
