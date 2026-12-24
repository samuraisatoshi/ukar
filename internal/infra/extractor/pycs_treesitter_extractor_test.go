//go:build cgo

package extractor_test

// pycs_treesitter_extractor_test.go — unit tests for PyTSFileExtractor and
// CSTSFileExtractor. Uses real tree-sitter parsing; zero mocks.
// Reuses helpers (tseByFQN, tseRel, tseEntityFQNs, tseRelSummaries) declared
// in treesitter_extractor_test.go.

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

// ---------------------------------------------------------------------------
// PyTSFileExtractor tests
// ---------------------------------------------------------------------------

func TestPyTS_ClassDecl(t *testing.T) {
	src := []byte(`class Worker:
    def run(self):
        pass
`)
	e := extractor.NewPyTSFileExtractor()
	res, err := e.ExtractFile("svc/worker.py", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "worker.Worker")
	if ent == nil {
		t.Fatalf("entity worker.Worker not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindStruct {
		t.Errorf("expected EntityKindStruct, got %q", ent.Kind)
	}
}

func TestPyTS_MethodDecl(t *testing.T) {
	src := []byte(`class Worker:
    def run(self):
        pass
`)
	e := extractor.NewPyTSFileExtractor()
	res, err := e.ExtractFile("svc/worker.py", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "Worker.run")
	if ent == nil {
		t.Fatalf("entity Worker.run not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindMethod {
		t.Errorf("expected EntityKindMethod, got %q", ent.Kind)
	}
	rel := tseRel(res.Relations, "Worker.run", "Worker", domainmap.RelationKindReferences)
	if rel == nil {
		t.Errorf("expected references relation Worker.run→Worker; relations: %v", tseRelSummaries(res.Relations))
	} else if rel.Confidence != domainmap.ConfidenceExtracted {
		t.Errorf("expected ConfidenceExtracted=1.0, got %v", rel.Confidence)
	}
}

func TestPyTS_FunctionDecl(t *testing.T) {
	// hello calls an external module so it is connected and not dropped by finalize.
	src := []byte(`import pkg
def hello():
    pkg.do()
`)
	e := extractor.NewPyTSFileExtractor()
	res, err := e.ExtractFile("svc/hello.py", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "hello.hello")
	if ent == nil {
		t.Fatalf("entity hello.hello not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindFunc {
		t.Errorf("expected EntityKindFunc, got %q", ent.Kind)
	}
}

func TestPyTS_ImportRelation(t *testing.T) {
	src := []byte(`from pkg import X
`)
	e := extractor.NewPyTSFileExtractor()
	res, err := e.ExtractFile("app/mod.py", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "", "pkg", domainmap.RelationKindImports)
	if rel == nil {
		t.Errorf("expected imports relation → pkg; relations: %v", tseRelSummaries(res.Relations))
	} else if rel.Confidence != domainmap.ConfidenceExtracted {
		t.Errorf("expected ConfidenceExtracted, got %v", rel.Confidence)
	}
}

func TestPyTS_CallEdge(t *testing.T) {
	src := []byte(`import utils
def run():
    utils.process()
`)
	e := extractor.NewPyTSFileExtractor()
	res, err := e.ExtractFile("svc/run.py", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, ".run", "utils.process", domainmap.RelationKindCalls)
	if rel == nil {
		t.Errorf("expected calls edge run→utils.process; relations: %v", tseRelSummaries(res.Relations))
	} else if rel.Confidence != domainmap.ConfidenceInferred {
		t.Errorf("expected ConfidenceInferred=0.8, got %v", rel.Confidence)
	}
}

func TestPyTS_IsolatedNodesDropped(t *testing.T) {
	// A function that calls nothing and is never called → isolated node dropped.
	src := []byte(`def orphan():
    return 1
`)
	e := extractor.NewPyTSFileExtractor()
	res, err := e.ExtractFile("util/orphan.py", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	if ent := tseByFQN(res.Entities, "orphan.orphan"); ent != nil {
		t.Errorf("isolated node orphan.orphan should be dropped but was returned")
	}
}

// ---------------------------------------------------------------------------
// CSTSFileExtractor tests
// ---------------------------------------------------------------------------

func TestCSTS_ClassDecl(t *testing.T) {
	src := []byte(`class Worker {
    void Run() {}
}
`)
	e := extractor.NewCSTSFileExtractor()
	res, err := e.ExtractFile("svc/worker.cs", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "worker.Worker")
	if ent == nil {
		t.Fatalf("entity worker.Worker not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindStruct {
		t.Errorf("expected EntityKindStruct, got %q", ent.Kind)
	}
}

func TestCSTS_InterfaceDecl(t *testing.T) {
	src := []byte(`interface IRepo {
    void FindAll();
}
class Store : IRepo {
    public void FindAll() {}
}
`)
	e := extractor.NewCSTSFileExtractor()
	res, err := e.ExtractFile("svc/repo.cs", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "IRepo")
	if ent == nil {
		t.Fatalf("entity IRepo not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindInterface {
		t.Errorf("expected EntityKindInterface, got %q", ent.Kind)
	}
	rel := tseRel(res.Relations, "Store", "IRepo", domainmap.RelationKindImplements)
	if rel == nil {
		t.Errorf("expected implements relation Store→IRepo; relations: %v", tseRelSummaries(res.Relations))
	}
}

func TestCSTS_MethodDecl(t *testing.T) {
	src := []byte(`class Worker {
    void Run() {}
}
`)
	e := extractor.NewCSTSFileExtractor()
	res, err := e.ExtractFile("svc/worker.cs", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "Worker.Run")
	if ent == nil {
		t.Fatalf("entity Worker.Run not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindMethod {
		t.Errorf("expected EntityKindMethod, got %q", ent.Kind)
	}
	rel := tseRel(res.Relations, "Worker.Run", "Worker", domainmap.RelationKindReferences)
	if rel == nil {
		t.Errorf("expected references relation Worker.Run→Worker; relations: %v", tseRelSummaries(res.Relations))
	} else if rel.Confidence != domainmap.ConfidenceExtracted {
		t.Errorf("expected ConfidenceExtracted=1.0, got %v", rel.Confidence)
	}
}

func TestCSTS_UsingRelation(t *testing.T) {
	src := []byte(`using My.Namespace;
class App {
    void Init() {}
}
`)
	e := extractor.NewCSTSFileExtractor()
	res, err := e.ExtractFile("src/app.cs", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "", "My.Namespace", domainmap.RelationKindImports)
	if rel == nil {
		t.Errorf("expected imports relation → My.Namespace; relations: %v", tseRelSummaries(res.Relations))
	} else if rel.Confidence != domainmap.ConfidenceExtracted {
		t.Errorf("expected ConfidenceExtracted, got %v", rel.Confidence)
	}
}

func TestCSTS_CallEdge(t *testing.T) {
	src := []byte(`class Worker {
    void Run() {
        Helper();
    }
    void Helper() {}
}
`)
	e := extractor.NewCSTSFileExtractor()
	res, err := e.ExtractFile("svc/worker.cs", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "Worker.Run", ".Helper", domainmap.RelationKindCalls)
	if rel == nil {
		t.Errorf("expected calls edge Worker.Run→Helper; relations: %v", tseRelSummaries(res.Relations))
	} else if rel.Confidence != domainmap.ConfidenceInferred {
		t.Errorf("expected ConfidenceInferred=0.8, got %v", rel.Confidence)
	}
}

func TestCSTS_IsolatedNodesDropped(t *testing.T) {
	// A class with no methods and no base list → isolated node dropped.
	src := []byte(`class Orphan {}
`)
	e := extractor.NewCSTSFileExtractor()
	res, err := e.ExtractFile("svc/orphan.cs", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	if ent := tseByFQN(res.Entities, "Orphan"); ent != nil {
		t.Errorf("isolated node Orphan should be dropped but was returned")
	}
}
