package extractor_test

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

// testdataRoot returns the absolute path to the testdata directory,
// resolved relative to this test file so it works regardless of the
// working directory set by the test runner.
func testdataRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Join(filepath.Dir(thisFile), "testdata")
}

// hasEntity returns true if ents contains an entity with the given fqn and kind.
func hasEntity(ents []domainmap.CodeEntity, fqn string, kind domainmap.EntityKind) bool {
	for _, e := range ents {
		if e.FQN == fqn && e.Kind == kind {
			return true
		}
	}
	return false
}

// hasRelation returns true if rels contains a relation with the given (from, to, kind).
func hasRelation(rels []domainmap.Relation, from, to string, kind domainmap.RelationKind) bool {
	for _, r := range rels {
		if r.From == from && r.To == to && r.Kind == kind {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Syntax mode
// ---------------------------------------------------------------------------

func TestGoExtractor_Syntax_Entities(t *testing.T) {
	root := testdataRoot(t)
	ex := extractor.NewGoExtractor()

	res, err := ex.Extract(context.Background(), domainmap.ExtractOptions{
		Mode:        domainmap.ExtractModeSyntax,
		Root:        root,
		WorkspaceID: "ws-test",
		Language:    extractor.Language,
	})
	if err != nil {
		t.Fatalf("Extract returned error: %v", err)
	}

	// --- package entities ---
	for _, tc := range []struct {
		fqn  string
		kind domainmap.EntityKind
	}{
		{"testmod/pkga", domainmap.EntityKindPackage},
		{"testmod/pkgb", domainmap.EntityKindPackage},
	} {
		if !hasEntity(res.Entities, tc.fqn, tc.kind) {
			t.Errorf("missing entity fqn=%q kind=%q", tc.fqn, tc.kind)
		}
	}

	// --- pkga declarations ---
	pkgaDecls := []struct {
		fqn  string
		kind domainmap.EntityKind
	}{
		{"testmod/pkga.Doer", domainmap.EntityKindInterface},
		{"testmod/pkga.Namer", domainmap.EntityKindInterface},
		{"testmod/pkga.ComboDoer", domainmap.EntityKindInterface},
		{"testmod/pkga.Helper", domainmap.EntityKindFunc},
		{"testmod/pkga.Version", domainmap.EntityKindConst},
		{"testmod/pkga.DefaultName", domainmap.EntityKindVar},
	}
	for _, tc := range pkgaDecls {
		if !hasEntity(res.Entities, tc.fqn, tc.kind) {
			t.Errorf("missing entity fqn=%q kind=%q", tc.fqn, tc.kind)
		}
	}

	// --- pkgb declarations ---
	pkgbDecls := []struct {
		fqn  string
		kind domainmap.EntityKind
	}{
		{"testmod/pkgb.Base", domainmap.EntityKindStruct},
		{"testmod/pkgb.Worker", domainmap.EntityKindStruct},
		{"testmod/pkgb.Worker.Do", domainmap.EntityKindMethod},
		{"testmod/pkgb.Worker.Name", domainmap.EntityKindMethod},
		{"testmod/pkgb.Run", domainmap.EntityKindFunc},
	}
	for _, tc := range pkgbDecls {
		if !hasEntity(res.Entities, tc.fqn, tc.kind) {
			t.Errorf("missing entity fqn=%q kind=%q", tc.fqn, tc.kind)
		}
	}
}

// entityByFQN returns the entity matching fqn, or nil.
func entityByFQN(ents []domainmap.CodeEntity, fqn string) *domainmap.CodeEntity {
	for i := range ents {
		if ents[i].FQN == fqn {
			return &ents[i]
		}
	}
	return nil
}

// TestGoExtractor_Syntax_EndLine: CD-DOMAINMAP-ENDLINE. go/ast's decl.End()
// gives the real closing-brace line for free — this must be captured, not
// just decl.Pos() (start), so file.edit-symbol (a later card) can replace a
// symbol's whole body via a domain-map lookup instead of a live LSP call.
func TestGoExtractor_Syntax_EndLine(t *testing.T) {
	root := testdataRoot(t)
	ex := extractor.NewGoExtractor()

	res, err := ex.Extract(context.Background(), domainmap.ExtractOptions{
		Mode:        domainmap.ExtractModeSyntax,
		Root:        root,
		WorkspaceID: "ws-test",
		Language:    extractor.Language,
	})
	if err != nil {
		t.Fatalf("Extract returned error: %v", err)
	}

	// testdata/pkgb/pkgb.go: func (w *Worker) Do() string { ... } spans
	// lines 17-19 (closing brace on line 19).
	doMethod := entityByFQN(res.Entities, "testmod/pkgb.Worker.Do")
	if doMethod == nil {
		t.Fatal("testmod/pkgb.Worker.Do entity not found")
	}
	if doMethod.EndLine != 19 {
		t.Errorf("Worker.Do EndLine = %d, want 19 (real closing brace line)", doMethod.EndLine)
	}
	if doMethod.EndLine <= doMethod.Line {
		t.Errorf("Worker.Do EndLine (%d) must be > Line (%d) for a multi-line body", doMethod.EndLine, doMethod.Line)
	}

	// type Worker struct { Base } spans lines 12-14.
	workerStruct := entityByFQN(res.Entities, "testmod/pkgb.Worker")
	if workerStruct == nil {
		t.Fatal("testmod/pkgb.Worker entity not found")
	}
	if workerStruct.EndLine != 14 {
		t.Errorf("Worker EndLine = %d, want 14 (real closing brace line)", workerStruct.EndLine)
	}
}

func TestGoExtractor_Syntax_WorkspaceID(t *testing.T) {
	root := testdataRoot(t)
	ex := extractor.NewGoExtractor()
	const wsID = "ws-syntax-check"

	res, err := ex.Extract(context.Background(), domainmap.ExtractOptions{
		Mode:        domainmap.ExtractModeSyntax,
		Root:        root,
		WorkspaceID: wsID,
	})
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}
	for _, e := range res.Entities {
		if e.WorkspaceID != wsID {
			t.Errorf("entity %q: got WorkspaceID=%q, want %q", e.FQN, e.WorkspaceID, wsID)
		}
	}
}

func TestGoExtractor_Syntax_ImportsRelation(t *testing.T) {
	root := testdataRoot(t)
	ex := extractor.NewGoExtractor()

	res, err := ex.Extract(context.Background(), domainmap.ExtractOptions{
		Mode:        domainmap.ExtractModeSyntax,
		Root:        root,
		WorkspaceID: "ws-test",
	})
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}

	if !hasRelation(res.Relations, "testmod/pkgb", "testmod/pkga", domainmap.RelationKindImports) {
		t.Error("missing imports relation: testmod/pkgb → testmod/pkga")
	}
}

func TestGoExtractor_Syntax_EmbedsRelation(t *testing.T) {
	root := testdataRoot(t)
	ex := extractor.NewGoExtractor()

	res, err := ex.Extract(context.Background(), domainmap.ExtractOptions{
		Mode:        domainmap.ExtractModeSyntax,
		Root:        root,
		WorkspaceID: "ws-test",
	})
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}

	// Worker embeds Base (struct embed).
	if !hasRelation(res.Relations, "testmod/pkgb.Worker", "testmod/pkgb.Base", domainmap.RelationKindEmbeds) {
		t.Error("missing embeds relation: testmod/pkgb.Worker → testmod/pkgb.Base")
	}

	// ComboDoer embeds Doer (interface embed).
	if !hasRelation(res.Relations, "testmod/pkga.ComboDoer", "testmod/pkga.Doer", domainmap.RelationKindEmbeds) {
		t.Error("missing embeds relation: testmod/pkga.ComboDoer → testmod/pkga.Doer")
	}
}

// ---------------------------------------------------------------------------
// Type-check mode
// ---------------------------------------------------------------------------

func TestGoExtractor_TypeCheck_ImplementsRelation(t *testing.T) {
	root := testdataRoot(t)
	ex := extractor.NewGoExtractor()

	res, err := ex.Extract(context.Background(), domainmap.ExtractOptions{
		Mode:        domainmap.ExtractModeTypeCheck,
		Root:        root,
		WorkspaceID: "ws-test",
	})
	if err != nil {
		t.Fatalf("Extract type_check error: %v", err)
	}

	// *Worker implements Doer (pointer receiver).
	if !hasRelation(res.Relations, "testmod/pkgb.Worker", "testmod/pkga.Doer", domainmap.RelationKindImplements) {
		t.Error("missing implements relation: testmod/pkgb.Worker → testmod/pkga.Doer")
		t.Log("all relations:")
		for _, r := range res.Relations {
			t.Logf("  %s --[%s]--> %s", r.From, r.Kind, r.To)
		}
	}

	// *Worker also implements Namer.
	if !hasRelation(res.Relations, "testmod/pkgb.Worker", "testmod/pkga.Namer", domainmap.RelationKindImplements) {
		t.Error("missing implements relation: testmod/pkgb.Worker → testmod/pkga.Namer")
	}
}

// TestGoExtractor_TypeCheck_ImplementsRelation_MarkedVerified is the direct
// regression test for CD-DOMAINMAP-SCOPE-OVERLAP-RESIDUALS round-2 review
// Critical: an "implements" edge from typecheck_pass.go's REAL
// types.Implements() check must carry the type-checker-verified provenance
// marker query_service.Implementors relies on — Confidence alone does not
// distinguish this from a tree-sitter/regex extractor's syntax-only guess
// (several of which also emit domainmap.ConfidenceExtracted for the SAME
// RelationKind from a purely textual "implements" clause).
func TestGoExtractor_TypeCheck_ImplementsRelation_MarkedVerified(t *testing.T) {
	root := testdataRoot(t)
	ex := extractor.NewGoExtractor()

	res, err := ex.Extract(context.Background(), domainmap.ExtractOptions{
		Mode:        domainmap.ExtractModeTypeCheck,
		Root:        root,
		WorkspaceID: "ws-test",
	})
	if err != nil {
		t.Fatalf("Extract type_check error: %v", err)
	}

	var found bool
	for _, r := range res.Relations {
		if r.From == "testmod/pkgb.Worker" && r.To == "testmod/pkga.Doer" && r.Kind == domainmap.RelationKindImplements {
			found = true
			if r.Metadata[domainmap.MetadataKeyVerifiedBy] != domainmap.VerifiedByTypeCheck {
				t.Errorf("implements edge must be marked %q=%q, got Metadata=%v",
					domainmap.MetadataKeyVerifiedBy, domainmap.VerifiedByTypeCheck, r.Metadata)
			}
		}
	}
	if !found {
		t.Fatal("expected implements relation testmod/pkgb.Worker → testmod/pkga.Doer not found")
	}
	var methodEdge bool
	for _, r := range res.Relations {
		if r.From == "testmod/pkgb.Worker.Do" && r.To == "testmod/pkga.Doer.Do" && r.Kind == domainmap.RelationKindImplements {
			methodEdge = true
			if r.Metadata[domainmap.MetadataKeyVerifiedBy] != domainmap.VerifiedByTypeCheck {
				t.Errorf("method implements edge must be marked %q=%q, got Metadata=%v",
					domainmap.MetadataKeyVerifiedBy, domainmap.VerifiedByTypeCheck, r.Metadata)
			}
		}
	}
	if !methodEdge {
		t.Fatal("expected method-level implements relation testmod/pkgb.Worker.Do → testmod/pkga.Doer.Do not found")
	}
}

func TestGoExtractor_TypeCheck_CallsRelations(t *testing.T) {
	root := testdataRoot(t)
	ex := extractor.NewGoExtractor()

	res, err := ex.Extract(context.Background(), domainmap.ExtractOptions{
		Mode:        domainmap.ExtractModeTypeCheck,
		Root:        root,
		WorkspaceID: "ws-test",
	})
	if err != nil {
		t.Fatalf("Extract type_check error: %v", err)
	}

	// Worker.Do calls pkga.Helper.
	if !hasRelation(res.Relations, "testmod/pkgb.Worker.Do", "testmod/pkga.Helper", domainmap.RelationKindCalls) {
		t.Error("missing calls relation: testmod/pkgb.Worker.Do → testmod/pkga.Helper")
		t.Log("all relations:")
		for _, r := range res.Relations {
			t.Logf("  %s --[%s]--> %s", r.From, r.Kind, r.To)
		}
	}

	// Run calls Worker.Do.
	if !hasRelation(res.Relations, "testmod/pkgb.Run", "testmod/pkgb.Worker.Do", domainmap.RelationKindCalls) {
		t.Error("missing calls relation: testmod/pkgb.Run → testmod/pkgb.Worker.Do")
	}
}

func TestGoExtractor_TypeCheck_IncludesSyntaxEntities(t *testing.T) {
	root := testdataRoot(t)
	ex := extractor.NewGoExtractor()

	res, err := ex.Extract(context.Background(), domainmap.ExtractOptions{
		Mode:        domainmap.ExtractModeTypeCheck,
		Root:        root,
		WorkspaceID: "ws-test",
	})
	if err != nil {
		t.Fatalf("Extract type_check error: %v", err)
	}

	// type_check mode must also produce all syntax-mode entities.
	if !hasEntity(res.Entities, "testmod/pkga.Helper", domainmap.EntityKindFunc) {
		t.Error("type_check mode missing entity: testmod/pkga.Helper")
	}
	if !hasEntity(res.Entities, "testmod/pkgb.Worker", domainmap.EntityKindStruct) {
		t.Error("type_check mode missing entity: testmod/pkgb.Worker")
	}
}

func TestGoExtractor_ContextCancellation(t *testing.T) {
	root := testdataRoot(t)
	ex := extractor.NewGoExtractor()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	_, err := ex.Extract(ctx, domainmap.ExtractOptions{
		Mode:        domainmap.ExtractModeSyntax,
		Root:        root,
		WorkspaceID: "ws-test",
	})
	// We don't assert error != nil because packages.Load may complete before
	// the cancellation is detected. Either a nil result or a context error is
	// acceptable; the test simply ensures no panic occurs.
	_ = err
}
