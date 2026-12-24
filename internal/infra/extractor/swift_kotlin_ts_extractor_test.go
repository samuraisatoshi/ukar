//go:build cgo

package extractor_test

// swift_kotlin_ts_extractor_test.go — unit tests for SwiftTSFileExtractor
// and KotlinTSFileExtractor. Uses real tree-sitter parsing; zero mocks.
// Reuses helpers (tseByFQN, tseRel, tseEntityFQNs, tseRelSummaries) from
// treesitter_extractor_test.go.

import (
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

// ---------------------------------------------------------------------------
// SwiftTSFileExtractor tests
// ---------------------------------------------------------------------------

func TestSwiftTS_ClassDecl(t *testing.T) {
	src := []byte(`
class Animal {
    func speak() -> String { return "" }
}
`)
	e := extractor.NewSwiftTSFileExtractor()
	res, err := e.ExtractFile("src/animal.swift", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "Animal")
	if ent == nil {
		t.Fatalf("entity Animal not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindStruct {
		t.Errorf("expected EntityKindStruct, got %q", ent.Kind)
	}
}

func TestSwiftTS_MethodAndReferences(t *testing.T) {
	src := []byte(`
class Service {
    func run() { self.start() }
    func start() {}
}
`)
	e := extractor.NewSwiftTSFileExtractor()
	res, err := e.ExtractFile("svc/service.swift", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	if tseByFQN(res.Entities, "Service") == nil {
		t.Errorf("entity Service not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if tseByFQN(res.Entities, "Service.run") == nil {
		t.Errorf("entity Service.run not found; got: %v", tseEntityFQNs(res.Entities))
	}
	rel := tseRel(res.Relations, "Service.run", "Service", domainmap.RelationKindReferences)
	if rel == nil {
		t.Errorf("expected references Service.run→Service; relations: %v", tseRelSummaries(res.Relations))
	}
}

func TestSwiftTS_ProtocolDecl(t *testing.T) {
	src := []byte(`
protocol Walker {
    func walk()
}
class Dog: Walker {
    func walk() { print("walk") }
}
`)
	e := extractor.NewSwiftTSFileExtractor()
	res, err := e.ExtractFile("model/dog.swift", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "Walker")
	if ent == nil {
		t.Fatalf("entity Walker not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindInterface {
		t.Errorf("expected EntityKindInterface, got %q", ent.Kind)
	}
	rel := tseRel(res.Relations, "Dog", "Walker", domainmap.RelationKindImplements)
	if rel == nil {
		t.Errorf("expected implements Dog→Walker; relations: %v", tseRelSummaries(res.Relations))
	}
}

func TestSwiftTS_ImportRelation(t *testing.T) {
	src := []byte(`
import Foundation
class Obj {
    func use() { Foundation.log() }
}
`)
	e := extractor.NewSwiftTSFileExtractor()
	res, err := e.ExtractFile("obj/obj.swift", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "", "Foundation", domainmap.RelationKindImports)
	if rel == nil {
		t.Errorf("expected imports →Foundation; relations: %v", tseRelSummaries(res.Relations))
	}
	if rel.Confidence != domainmap.ConfidenceExtracted {
		t.Errorf("expected ConfidenceExtracted, got %v", rel.Confidence)
	}
}

func TestSwiftTS_CallEdge(t *testing.T) {
	src := []byte(`
import Logger
class Handler {
    func handle() { Logger.log("msg") }
}
`)
	e := extractor.NewSwiftTSFileExtractor()
	res, err := e.ExtractFile("handler/handler.swift", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "Handler.handle", "Logger.log", domainmap.RelationKindCalls)
	if rel == nil {
		t.Errorf("expected calls Handler.handle→Logger.log; relations: %v", tseRelSummaries(res.Relations))
	}
	if rel.Confidence != domainmap.ConfidenceInferred {
		t.Errorf("expected ConfidenceInferred, got %v", rel.Confidence)
	}
}

func TestSwiftTS_StructDecl(t *testing.T) {
	src := []byte(`
struct Point {
    var x: Double = 0
    func distanceTo(_ other: Point) -> Double { return x }
}
`)
	e := extractor.NewSwiftTSFileExtractor()
	res, err := e.ExtractFile("geo/point.swift", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "Point")
	if ent == nil {
		t.Fatalf("entity Point not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindStruct {
		t.Errorf("expected EntityKindStruct for struct, got %q", ent.Kind)
	}
}

func TestSwiftTS_ExtensionMethodsInType(t *testing.T) {
	src := []byte(`
class Dog {
    func bark() { self.run() }
    func run() {}
}
extension Dog {
    func fetch() { self.bark() }
}
`)
	e := extractor.NewSwiftTSFileExtractor()
	res, err := e.ExtractFile("model/dog.swift", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	fetchEnt := tseByFQN(res.Entities, "Dog.fetch")
	if fetchEnt == nil {
		t.Fatalf("entity Dog.fetch not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if fetchEnt.Kind != domainmap.EntityKindMethod {
		t.Errorf("expected EntityKindMethod for extension method, got %q", fetchEnt.Kind)
	}
}

func TestSwiftTS_Inheritance(t *testing.T) {
	src := []byte(`
class Animal {
    func speak() {}
}
class Dog: Animal {
    override func speak() { super.speak() }
}
`)
	e := extractor.NewSwiftTSFileExtractor()
	res, err := e.ExtractFile("model/dog.swift", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "Dog", "Animal", domainmap.RelationKindEmbeds)
	if rel == nil {
		t.Errorf("expected embeds Dog→Animal; relations: %v", tseRelSummaries(res.Relations))
	}
}

// ---------------------------------------------------------------------------
// KotlinTSFileExtractor tests
// ---------------------------------------------------------------------------

func TestKtTS_ClassDecl(t *testing.T) {
	src := []byte(`
class Animal(val name: String) {
    fun speak(): String { return name }
}
`)
	e := extractor.NewKotlinTSFileExtractor()
	res, err := e.ExtractFile("src/animal.kt", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "Animal")
	if ent == nil {
		t.Fatalf("entity Animal not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindStruct {
		t.Errorf("expected EntityKindStruct, got %q", ent.Kind)
	}
}

func TestKtTS_DataClassDecl(t *testing.T) {
	src := []byte(`
data class Point(val x: Double, val y: Double) {
    fun norm(): Double { return x }
}
`)
	e := extractor.NewKotlinTSFileExtractor()
	res, err := e.ExtractFile("geo/point.kt", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "Point")
	if ent == nil {
		t.Fatalf("entity Point not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindStruct {
		t.Errorf("expected EntityKindStruct for data class, got %q", ent.Kind)
	}
}

func TestKtTS_InterfaceDecl(t *testing.T) {
	src := []byte(`
interface Walker {
    fun walk()
}
class Dog : Walker {
    override fun walk() { println("walk") }
}
`)
	e := extractor.NewKotlinTSFileExtractor()
	res, err := e.ExtractFile("model/dog.kt", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "Walker")
	if ent == nil {
		t.Fatalf("entity Walker not found; got: %v", tseEntityFQNs(res.Entities))
	}
	if ent.Kind != domainmap.EntityKindInterface {
		t.Errorf("expected EntityKindInterface, got %q", ent.Kind)
	}
	rel := tseRel(res.Relations, "Dog", "Walker", domainmap.RelationKindImplements)
	if rel == nil {
		t.Errorf("expected implements Dog→Walker; relations: %v", tseRelSummaries(res.Relations))
	}
}

func TestKtTS_FuncDecl(t *testing.T) {
	src := []byte(`
class Greeter {
    fun greet(name: String): String { return println(name) }
}
fun greet(name: String): String {
    println(name)
    return name
}
`)
	e := extractor.NewKotlinTSFileExtractor()
	res, err := e.ExtractFile("util/greet.kt", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	// top-level function
	fn := tseByFQN(res.Entities, "greet.greet")
	if fn == nil {
		t.Errorf("top-level greet not found; got: %v", tseEntityFQNs(res.Entities))
	}
	// method on Greeter
	method := tseByFQN(res.Entities, "Greeter.greet")
	if method == nil {
		t.Errorf("method Greeter.greet not found; got: %v", tseEntityFQNs(res.Entities))
	}
}

func TestKtTS_ImportRelation(t *testing.T) {
	src := []byte(`
import java.util.List
class Repo {
    fun all(): String { return List.toString() }
}
`)
	e := extractor.NewKotlinTSFileExtractor()
	res, err := e.ExtractFile("repo/repo.kt", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	rel := tseRel(res.Relations, "", "java.util.List", domainmap.RelationKindImports)
	if rel == nil {
		t.Errorf("expected imports →java.util.List; relations: %v", tseRelSummaries(res.Relations))
	}
	if rel.Confidence != domainmap.ConfidenceExtracted {
		t.Errorf("expected ConfidenceExtracted, got %v", rel.Confidence)
	}
}

func TestKtTS_CallEdge(t *testing.T) {
	src := []byte(`
import java.util.List
class Handler {
    fun handle() {
        List.copyOf(emptyList())
    }
}
`)
	e := extractor.NewKotlinTSFileExtractor()
	res, err := e.ExtractFile("handler/handler.kt", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	found := false
	for _, rel := range res.Relations {
		if rel.Kind == domainmap.RelationKindCalls &&
			strings.HasSuffix(rel.From, "Handler.handle") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected calls edge from Handler.handle; relations: %v", tseRelSummaries(res.Relations))
	}
}

func TestKtTS_ObjectDecl(t *testing.T) {
	src := []byte(`
object Singleton {
    fun get(): String { return "instance" }
}
class Client {
    fun use() { Singleton.get() }
}
`)
	e := extractor.NewKotlinTSFileExtractor()
	res, err := e.ExtractFile("util/singleton.kt", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile error: %v", err)
	}
	ent := tseByFQN(res.Entities, "Singleton")
	if ent == nil {
		t.Fatalf("entity Singleton not found; got: %v", tseEntityFQNs(res.Entities))
	}
	rel := tseRel(res.Relations, "Client.use", "singleton.Singleton.get", domainmap.RelationKindCalls)
	if rel == nil {
		// call edge may use mod prefix; check any calls from use→Singleton.get
		for _, r := range res.Relations {
			if r.Kind == domainmap.RelationKindCalls &&
				strings.HasSuffix(r.From, "Client.use") &&
				strings.HasSuffix(r.To, "Singleton.get") {
				rel = &r
				break
			}
		}
	}
	if rel == nil {
		t.Errorf("expected calls Client.use→Singleton.get; relations: %v", tseRelSummaries(res.Relations))
	}
}
