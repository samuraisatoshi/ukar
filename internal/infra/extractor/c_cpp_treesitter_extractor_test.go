//go:build cgo

package extractor_test

// c_cpp_treesitter_extractor_test.go — unit tests for CTSFileExtractor and
// CppTSFileExtractor. Uses real tree-sitter parsing; zero mocks.

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

// ---------------------------------------------------------------------------
// CTSFileExtractor tests
// ---------------------------------------------------------------------------

func TestCTS_StructDecl(t *testing.T) {
	src := []byte(`struct Point { int x; int y; };`)
	e := extractor.NewCTSFileExtractor()
	res, err := e.ExtractFile("foo.c", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "foo.Point")
	if ent == nil {
		t.Fatalf("entity foo.Point not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindStruct {
		t.Errorf("expected EntityKindStruct, got %q", ent.Kind)
	}
}

func TestCTS_FuncDecl(t *testing.T) {
	src := []byte(`int helper() { return 1; }
int main() { helper(); }
`)
	e := extractor.NewCTSFileExtractor()
	res, err := e.ExtractFile("main.c", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	main := tseByFQN(res.Entities, "main.main")
	if main == nil {
		t.Fatalf("entity main.main not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if main.Kind != domainmap.EntityKindFunc {
		t.Errorf("expected EntityKindFunc, got %q", main.Kind)
	}
	helper := tseByFQN(res.Entities, "main.helper")
	if helper == nil {
		t.Fatalf("entity main.helper not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if helper.Kind != domainmap.EntityKindFunc {
		t.Errorf("expected EntityKindFunc, got %q", helper.Kind)
	}
}

func TestCTS_IncludeRelation(t *testing.T) {
	src := []byte(`#include "util.h"
#include <stdio.h>
struct Dummy { int x; };
`)
	e := extractor.NewCTSFileExtractor()
	res, err := e.ExtractFile("app.c", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "app", "util.h", domainmap.RelationKindImports)
	if rel == nil {
		t.Errorf("expected imports relation app→util.h; relations: %v", tseRelSummaries(res.Relations))
	}
	rel = tseRel(res.Relations, "app", "stdio.h", domainmap.RelationKindImports)
	if rel == nil {
		t.Errorf("expected imports relation app→stdio.h; relations: %v", tseRelSummaries(res.Relations))
	}
}

func TestCTS_CallEdge(t *testing.T) {
	src := []byte(`void callee() {}
void caller() { callee(); }
`)
	e := extractor.NewCTSFileExtractor()
	res, err := e.ExtractFile("svc.c", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "svc.caller", "svc.callee", domainmap.RelationKindCalls)
	if rel == nil {
		t.Fatalf("expected calls edge svc.caller→svc.callee; relations: %v", tseRelSummaries(res.Relations))
	}
	if rel.Confidence != domainmap.ConfidenceInferred {
		t.Errorf("expected ConfidenceInferred=0.8, got %v", rel.Confidence)
	}
}

func TestCTS_IsolatedNodesDropped(t *testing.T) {
	src := []byte(`void loner() { return; }`)
	e := extractor.NewCTSFileExtractor()
	res, err := e.ExtractFile("solo.c", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	if ent := tseByFQN(res.Entities, "solo.loner"); ent != nil {
		t.Errorf("isolated node solo.loner should be dropped but was returned")
	}
}

// ---------------------------------------------------------------------------
// CppTSFileExtractor tests
// ---------------------------------------------------------------------------

func TestCppTS_ClassDecl(t *testing.T) {
	src := []byte(`class Shape {
public:
    void draw() {}
};
`)
	e := extractor.NewCppTSFileExtractor()
	res, err := e.ExtractFile("geo.cpp", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "geo.Shape")
	if ent == nil {
		t.Fatalf("entity geo.Shape not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindStruct {
		t.Errorf("expected EntityKindStruct, got %q", ent.Kind)
	}
}

func TestCppTS_MethodDecl(t *testing.T) {
	src := []byte(`class Shape {
public:
    void draw() {}
};
`)
	e := extractor.NewCppTSFileExtractor()
	res, err := e.ExtractFile("geo.cpp", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "geo.Shape.draw")
	if ent == nil {
		t.Fatalf("entity geo.Shape.draw not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindMethod {
		t.Errorf("expected EntityKindMethod, got %q", ent.Kind)
	}
	rel := tseRel(res.Relations, "Shape.draw", "geo.Shape", domainmap.RelationKindReferences)
	if rel == nil {
		t.Errorf("expected references relation Shape.draw→geo.Shape; relations: %v", tseRelSummaries(res.Relations))
	}
}

func TestCppTS_IncludeRelation(t *testing.T) {
	src := []byte(`#include "base.h"
class Foo {
public:
    void run() {}
};
`)
	e := extractor.NewCppTSFileExtractor()
	res, err := e.ExtractFile("mod.cpp", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "mod", "base.h", domainmap.RelationKindImports)
	if rel == nil {
		t.Errorf("expected imports relation mod→base.h; relations: %v", tseRelSummaries(res.Relations))
	}
}

func TestCppTS_CallEdge(t *testing.T) {
	src := []byte(`void helper() {}
void driver() { helper(); }
`)
	e := extractor.NewCppTSFileExtractor()
	res, err := e.ExtractFile("eng.cpp", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "eng.driver", "eng.helper", domainmap.RelationKindCalls)
	if rel == nil {
		t.Fatalf("expected calls edge eng.driver→eng.helper; relations: %v", tseRelSummaries(res.Relations))
	}
	if rel.Confidence != domainmap.ConfidenceInferred {
		t.Errorf("expected ConfidenceInferred=0.8, got %v", rel.Confidence)
	}
}

func TestCppTS_NamespaceScope(t *testing.T) {
	src := []byte(`namespace Net {
    class Socket {
    public:
        void connect() {}
    };
}
`)
	e := extractor.NewCppTSFileExtractor()
	res, err := e.ExtractFile("net.cpp", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	socket := tseByFQN(res.Entities, "Net.Socket")
	if socket == nil {
		t.Fatalf("entity Net.Socket not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if socket.Kind != domainmap.EntityKindStruct {
		t.Errorf("expected EntityKindStruct, got %q", socket.Kind)
	}
	connect := tseByFQN(res.Entities, "Net.Socket.connect")
	if connect == nil {
		t.Fatalf("entity Net.Socket.connect not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if connect.Kind != domainmap.EntityKindMethod {
		t.Errorf("expected EntityKindMethod, got %q", connect.Kind)
	}
}
