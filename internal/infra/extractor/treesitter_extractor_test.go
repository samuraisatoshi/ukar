//go:build cgo

package extractor_test

// treesitter_extractor_test.go — unit tests for GoTSFileExtractor and TSTSFileExtractor.
// Uses real tree-sitter parsing; zero mocks.
// Covers: func/method/type/import/call for Go (T02) and class/interface/import/call for TS (T03).

import (
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func tseByFQN(entities []domainmap.CodeEntity, fqnSuffix string) *domainmap.CodeEntity {
	for i := range entities {
		if strings.HasSuffix(entities[i].FQN, fqnSuffix) {
			return &entities[i]
		}
	}
	return nil
}

func tseRel(rels []domainmap.Relation, fromSuffix, toSuffix string, kind domainmap.RelationKind) *domainmap.Relation {
	for i := range rels {
		r := &rels[i]
		if strings.HasSuffix(r.From, fromSuffix) &&
			strings.HasSuffix(r.To, toSuffix) &&
			r.Kind == kind {
			return r
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// GoTSFileExtractor tests
// ---------------------------------------------------------------------------

func TestGoTS_FunctionDecl(t *testing.T) {
	// Hello calls an external package so it is connected and not dropped by finalize.
	src := []byte(`package svc
import "github.com/ext/pkg"
func Hello() string { pkg.Do(); return "hi" }
`)
	e := extractor.NewGoTSFileExtractor()
	res, err := e.ExtractFile("svc/hello.go", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "svc.Hello")
	if ent == nil {
		t.Fatalf("entity svc.Hello not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindFunc {
		t.Errorf("expected EntityKindFunc, got %q", ent.Kind)
	}
}

func TestGoTS_MethodDecl(t *testing.T) {
	src := []byte(`package svc
type Worker struct{}
func (w *Worker) Run() string { return "" }
`)
	e := extractor.NewGoTSFileExtractor()
	res, err := e.ExtractFile("svc/worker.go", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	if tseByFQN(res.Entities, "svc.Worker") == nil {
		t.Errorf("entity svc.Worker not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if tseByFQN(res.Entities, "svc.Worker.Run") == nil {
		t.Errorf("entity svc.Worker.Run not found; got: %v", tseEntityFQNs(res.Entities))
	}
	// method references its receiver type
	rel := tseRel(res.Relations, "svc.Worker.Run", "svc.Worker", domainmap.RelationKindReferences)
	if rel == nil {
		t.Errorf("expected references relation Worker.Run→Worker; relations: %v", tseRelSummaries(res.Relations))
	} else if rel.Confidence != domainmap.ConfidenceExtracted {
		t.Errorf("expected ConfidenceExtracted=1.0, got %v", rel.Confidence)
	}
}

func TestGoTS_TypeDeclStruct(t *testing.T) {
	// A struct with a method: the method creates a references relation → struct is connected.
	// (Pure interfaces without relations are isolated nodes and dropped; that is by design
	// for the tree-sitter fallback. Interface kind is covered in TestTSTS_InterfaceDecl.)
	src := []byte(`package repo
type Service struct{}
func (s *Service) Run() {}
`)
	e := extractor.NewGoTSFileExtractor()
	res, err := e.ExtractFile("repo/svc.go", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "repo.Service")
	if ent == nil {
		t.Fatalf("entity repo.Service not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindStruct {
		t.Errorf("expected EntityKindStruct, got %q", ent.Kind)
	}
}

func TestGoTS_ImportRelation(t *testing.T) {
	src := []byte(`package main
import "github.com/foo/bar"
func Use() {
	bar.Do()
}
`)
	e := extractor.NewGoTSFileExtractor()
	res, err := e.ExtractFile("cmd/main.go", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "", "github.com/foo/bar", domainmap.RelationKindImports)
	if rel == nil {
		t.Errorf("expected imports relation → github.com/foo/bar; relations: %v", tseRelSummaries(res.Relations))
	} else if rel.Confidence != domainmap.ConfidenceExtracted {
		t.Errorf("expected ConfidenceExtracted, got %v", rel.Confidence)
	}
}

func TestGoTS_CallEdge(t *testing.T) {
	src := []byte(`package main
import "github.com/foo/bar"
func Run() {
	bar.DoSomething()
}
`)
	e := extractor.NewGoTSFileExtractor()
	res, err := e.ExtractFile("cmd/run.go", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "main.Run", "github.com/foo/bar.DoSomething", domainmap.RelationKindCalls)
	if rel == nil {
		t.Errorf("expected calls edge Run→bar.DoSomething; relations: %v", tseRelSummaries(res.Relations))
	} else if rel.Confidence != domainmap.ConfidenceInferred {
		t.Errorf("expected ConfidenceInferred=0.8, got %v", rel.Confidence)
	}
}

func TestGoTS_IsolatedNodesDropped(t *testing.T) {
	// A function that calls nothing and is never called → isolated node dropped.
	src := []byte(`package util
func Orphan() string { return "alone" }
`)
	e := extractor.NewGoTSFileExtractor()
	res, err := e.ExtractFile("util/orphan.go", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	// Orphan has no relations → should be absent from result
	if ent := tseByFQN(res.Entities, "util.Orphan"); ent != nil {
		t.Errorf("isolated node util.Orphan should be dropped but was returned")
	}
}

// ---------------------------------------------------------------------------
// TSTSFileExtractor tests
// ---------------------------------------------------------------------------

func TestTSTS_ClassAndMethod(t *testing.T) {
	src := []byte(`
class MyService {
  run(): void {}
  process(): void { this.run(); }
}
`)
	e := extractor.NewTSTSFileExtractor()
	res, err := e.ExtractFile("src/service.ts", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	cls := tseByFQN(res.Entities, "MyService")
	if cls == nil {
		t.Fatalf("entity MyService not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if cls.Kind != domainmap.EntityKindStruct {
		t.Errorf("expected EntityKindStruct, got %q", cls.Kind)
	}
	if tseByFQN(res.Entities, "MyService.run") == nil {
		t.Errorf("entity MyService.run not found; got: %v", tseEntityFQNs(res.Entities))
	}
	// method references class
	rel := tseRel(res.Relations, "MyService.run", "MyService", domainmap.RelationKindReferences)
	if rel == nil {
		t.Errorf("expected references relation MyService.run→MyService; relations: %v", tseRelSummaries(res.Relations))
	}
}

func TestTSTS_InterfaceDecl(t *testing.T) {
	src := []byte(`
interface Repo {
  findAll(): void;
}
class Store implements Repo {
  findAll(): void {}
}
`)
	e := extractor.NewTSTSFileExtractor()
	res, err := e.ExtractFile("src/repo.ts", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "Repo")
	if ent == nil {
		t.Fatalf("entity Repo not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindInterface {
		t.Errorf("expected EntityKindInterface, got %q", ent.Kind)
	}
	rel := tseRel(res.Relations, "Store", "Repo", domainmap.RelationKindImplements)
	if rel == nil {
		t.Errorf("expected implements relation Store→Repo; relations: %v", tseRelSummaries(res.Relations))
	}
}

func TestTSTS_FunctionDecl(t *testing.T) {
	src := []byte(`
function greet(name: string): string {
  return name;
}
class App {
  init(): void { greet("world"); }
}
`)
	e := extractor.NewTSTSFileExtractor()
	res, err := e.ExtractFile("src/app.ts", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	if tseByFQN(res.Entities, "greet") == nil {
		t.Errorf("entity greet not found; got: %v", tseEntityFQNs(res.Entities))
	}
}

func TestTSTS_ImportRelation(t *testing.T) {
	src := []byte(`
import { Http } from 'axios';
class Client {
  fetch(): void { Http.get('/'); }
}
`)
	e := extractor.NewTSTSFileExtractor()
	res, err := e.ExtractFile("src/client.ts", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "", "axios", domainmap.RelationKindImports)
	if rel == nil {
		t.Errorf("expected imports relation → axios; relations: %v", tseRelSummaries(res.Relations))
	} else if rel.Confidence != domainmap.ConfidenceExtracted {
		t.Errorf("expected ConfidenceExtracted, got %v", rel.Confidence)
	}
}

func TestTSTS_CallEdgeInferred(t *testing.T) {
	src := []byte(`
import { Logger } from 'logger-lib';
class Handler {
  handle(): void { Logger.log("msg"); }
}
`)
	e := extractor.NewTSTSFileExtractor()
	res, err := e.ExtractFile("src/handler.ts", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "Handler.handle", "logger-lib.log", domainmap.RelationKindCalls)
	if rel == nil {
		t.Errorf("expected calls edge Handler.handle→logger-lib.log; relations: %v", tseRelSummaries(res.Relations))
	} else if rel.Confidence != domainmap.ConfidenceInferred {
		t.Errorf("expected ConfidenceInferred=0.8, got %v", rel.Confidence)
	}
}

func TestTSTS_ConfidenceTiers(t *testing.T) {
	if domainmap.ConfidenceExtracted != 1.0 {
		t.Errorf("ConfidenceExtracted = %v, want 1.0", domainmap.ConfidenceExtracted)
	}
	if domainmap.ConfidenceInferred != 0.8 {
		t.Errorf("ConfidenceInferred = %v, want 0.8", domainmap.ConfidenceInferred)
	}
	if domainmap.ConfidenceAmbiguous != 0.5 {
		t.Errorf("ConfidenceAmbiguous = %v, want 0.5", domainmap.ConfidenceAmbiguous)
	}
}

// ---------------------------------------------------------------------------
// Debug helpers
// ---------------------------------------------------------------------------

func tseEntityFQNs(ents []domainmap.CodeEntity) []string {
	fqns := make([]string, len(ents))
	for i, e := range ents {
		fqns[i] = string(e.Kind) + ":" + e.FQN
	}
	return fqns
}

func tseRelSummaries(rels []domainmap.Relation) []string {
	out := make([]string, len(rels))
	for i, r := range rels {
		out[i] = r.From + " --[" + string(r.Kind) + "]--> " + r.To
	}
	return out
}
