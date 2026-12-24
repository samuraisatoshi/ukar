//go:build cgo

package extractor_test

// kotlin_resolution_scope_test.go — unresolved cases, supertypes, imports, roots, counts, blast radius
// (CD-DOMAINMAP-KOTLIN-CALL-TARGET-FQN).

import (
	"bytes"
	"context"
	"log/slog"
	"sort"
	"strings"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

func TestKtResolve_UnreadableReceiverStaysAsWritten(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"a/Caller.kt": "package com.acme.a\n\nclass Caller {\n    fun f() {\n        mystery.go()\n        unknownFn()\n        val x = make()\n        x.go()\n    }\n}\n",
	})
	res := f.extract()
	from := f.mod("a/Caller") + ".Caller.f"
	for _, as := range []string{"mystery.go", "unknownFn", "x.go"} {
		rel := ktExactRel(res, from, as, domainmap.RelationKindCalls)
		if rel == nil {
			t.Errorf("f must keep %q as written; got %v", as, ktRelsFrom(res, from, domainmap.RelationKindCalls))
		} else if rel.Confidence != domainmap.ConfidenceAmbiguous {
			t.Errorf("unresolved %q confidence = %v, want ambiguous", as, rel.Confidence)
		}
	}
	f.assertNoDanglingPathTargets(res)
}

func TestKtResolve_AmbiguousSimpleNameStaysUnresolved(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"a/Gate.kt":   "package com.acme.a\n\nclass Gate {\n    fun due() {\n    }\n}\n",
		"b/Gate.kt":   "package com.acme.b\n\nclass Gate {\n    fun due() {\n    }\n}\n",
		"app/Both.kt": "package com.acme.app\n\nimport com.acme.a.*\nimport com.acme.b.*\n\nclass Both {\n    fun x(g: Gate) {\n        g.due()\n    }\n}\n",
	})
	res := f.extract()
	from := f.mod("app/Both") + ".Both.x"
	if ktExactRel(res, from, "g.due", domainmap.RelationKindCalls) == nil {
		t.Errorf("x must stay unresolved as g.due; got %v", ktRelsFrom(res, from, domainmap.RelationKindCalls))
	}
}

func TestKtResolve_DuplicateNameInTwoModulesStaysUnresolved(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"m1/Gate.kt": "package com.acme.core\n\nclass Gate {\n    fun due() {\n    }\n}\n",
		"m2/Gate.kt": "package com.acme.core\n\nclass Gate {\n    fun due() {\n    }\n}\n",
		"app/Use.kt": "package com.acme.app\n\nimport com.acme.core.Gate\n\nclass Use(private val g: Gate) {\n    fun f() {\n        g.due()\n    }\n}\n",
	})
	res := f.extract()
	from := f.mod("app/Use") + ".Use.f"
	if ktExactRel(res, from, "g.due", domainmap.RelationKindCalls) == nil {
		t.Errorf("f must stay unresolved as g.due even with an import; got %v", ktRelsFrom(res, from, domainmap.RelationKindCalls))
	}
}

func TestKtResolve_SupertypesAndInheritedMembers(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"p/Base.kt":   "package com.acme.p\n\nopen class Base {\n    fun baseFn() {\n    }\n}\n",
		"p/Runner.kt": "package com.acme.p\n\ninterface Runner {\n    fun run()\n}\n",
		"p/Child.kt":  "package com.acme.p\n\nclass Child : Base(), Runner {\n    override fun run() {\n    }\n}\n",
		"p/User.kt":   "package com.acme.p\n\nclass User(private val c: Child) {\n    fun go() {\n        c.baseFn()\n        c.run()\n    }\n}\n",
	})
	res := f.extract()
	child := f.mod("p/Child") + ".Child"
	if ktExactRel(res, child, f.mod("p/Base")+".Base", domainmap.RelationKindEmbeds) == nil {
		t.Errorf("Child must embed the entity Base; got %v", ktSummaries(res))
	}
	if ktExactRel(res, child, f.mod("p/Runner")+".Runner", domainmap.RelationKindImplements) == nil {
		t.Errorf("Child must implement the entity Runner; got %v", ktSummaries(res))
	}
	from := f.mod("p/User") + ".User.go"
	if ktExactRel(res, from, f.mod("p/Base")+".Base.baseFn", domainmap.RelationKindCalls) == nil {
		t.Errorf("go must reach the inherited Base.baseFn; got %v", ktRelsFrom(res, from, domainmap.RelationKindCalls))
	}
	if ktExactRel(res, from, child+".run", domainmap.RelationKindCalls) == nil {
		t.Errorf("go must reach Child.run; got %v", ktRelsFrom(res, from, domainmap.RelationKindCalls))
	}
}

func TestKtResolve_ImportsPointAtProjectEntitiesOnly(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"core/Gate.kt":  "package com.acme.core\n\nclass Gate {\n    fun due() {\n    }\n}\n",
		"app/Screen.kt": "package com.acme.app\n\nimport com.acme.core.Gate\nimport java.util.List\n\nclass Screen(private val g: Gate) {\n    fun a() {\n        g.due()\n    }\n}\n",
	})
	res := f.extract()
	mod := f.mod("app/Screen")
	if ktExactRel(res, mod, f.mod("core/Gate")+".Gate", domainmap.RelationKindImports) == nil {
		t.Errorf("the project import must point at the entity; got %v", ktSummaries(res))
	}
	if ktExactRel(res, mod, "java.util.List", domainmap.RelationKindImports) == nil {
		t.Errorf("an import outside the root must stay as written; got %v", ktSummaries(res))
	}
}

func TestKtResolve_OneRootOverTwoModulesResolvesAcrossThem(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"core/src/main/kotlin/com/acme/core/Store.kt": "package com.acme.core\n\nclass Store {\n    fun save() {\n    }\n}\n",
		"app/src/main/kotlin/com/acme/app/Screen.kt":  "package com.acme.app\n\nimport com.acme.core.Store\n\nclass Screen(private val store: Store) {\n    fun onTap() {\n        store.save()\n    }\n}\n",
	})
	res := f.extract()
	from := f.mod("app/src/main/kotlin/com/acme/app/Screen") + ".Screen.onTap"
	want := f.mod("core/src/main/kotlin/com/acme/core/Store") + ".Store.save"
	if ktExactRel(res, from, want, domainmap.RelationKindCalls) == nil {
		t.Errorf("onTap must call %s across modules; got %v", want, ktRelsFrom(res, from, domainmap.RelationKindCalls))
	}
}

func TestKtResolve_NamesThatAlreadyResolvedDoNotChange(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"util/singleton.kt": "object Singleton {\n    fun get(): String = \"i\"\n}\n\nclass Client {\n    fun use() {\n        Singleton.get()\n    }\n}\n",
	})
	res := f.extract()
	m := f.mod("util/singleton")
	have := map[string]bool{}
	for _, e := range res.Entities {
		have[e.FQN] = true
	}
	for _, want := range []string{m + ".Singleton", m + ".Singleton.get", m + ".Client", m + ".Client.use"} {
		if !have[want] {
			t.Errorf("entity %s missing; have %v", want, tseEntityFQNs(res.Entities))
		}
	}
	if ktExactRel(res, m+".Client.use", m+".Singleton.get", domainmap.RelationKindCalls) == nil {
		t.Errorf("same-file call must keep its name; got %v", ktSummaries(res))
	}
}

func TestKtResolve_LogsResolvedAndUnresolvedCounts(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"a/Gate.kt":   "package com.acme.a\n\nclass Gate {\n    fun due() {\n    }\n}\n",
		"a/Caller.kt": "package com.acme.a\n\nclass Caller(private val g: Gate) {\n    fun f() {\n        g.due()\n        mystery.go()\n    }\n}\n",
	})
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	defer slog.SetDefault(prev)
	f.extract()
	out := buf.String()
	for _, want := range []string{"kotlin call resolution", "resolved=1", "unresolved=1", "external=0"} {
		if !strings.Contains(out, want) {
			t.Errorf("log %q must contain %q", out, want)
		}
	}
}

// ktGraph is a tiny in-memory RelationGraph: breadth-first, depth-bounded.
type ktGraph struct{ rels []domainmap.Relation }

func (g ktGraph) walk(start string, depth int, forward bool, kinds []domainmap.RelationKind) []domainmap.Relation {
	ok := func(k domainmap.RelationKind) bool {
		for _, w := range kinds {
			if w == k {
				return true
			}
		}
		return len(kinds) == 0
	}
	seen := map[string]bool{start: true}
	frontier := []string{start}
	var out []domainmap.Relation
	for d := 0; d < depth && len(frontier) > 0; d++ {
		var next []string
		for _, n := range frontier {
			for _, r := range g.rels {
				from, to := r.From, r.To
				if !forward {
					from, to = r.To, r.From
				}
				if from != n || !ok(r.Kind) {
					continue
				}
				out = append(out, r)
				if !seen[to] {
					seen[to] = true
					next = append(next, to)
				}
			}
		}
		frontier = next
	}
	return out
}

func (g ktGraph) Descendants(_ context.Context, _, fqn string, kinds []domainmap.RelationKind, d int) ([]domainmap.Relation, error) {
	return g.walk(fqn, d, true, kinds), nil
}

func (g ktGraph) Ancestors(_ context.Context, _, fqn string, kinds []domainmap.RelationKind, d int) ([]domainmap.Relation, error) {
	return g.walk(fqn, d, false, kinds), nil
}

func TestKtResolve_BlastRadiusFollowsResolvedCallsBackwards(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"x/A.kt": "package com.acme.x\n\nclass A(private val b: B) {\n    fun run() {\n        b.mid()\n    }\n}\n",
		"x/B.kt": "package com.acme.x\n\nclass B(private val c: C) {\n    fun mid() {\n        c.leaf()\n    }\n}\n",
		"x/C.kt": "package com.acme.x\n\nclass C {\n    fun leaf() {\n    }\n}\n",
	})
	res := f.extract()
	svc := dmapp.NewImpactService(ktGraph{rels: res.Relations})
	kinds := []domainmap.RelationKind{domainmap.RelationKindCalls}
	a, b, c := f.mod("x/A")+".A.run", f.mod("x/B")+".B.mid", f.mod("x/C")+".C.leaf"

	deps, err := svc.Dependents(context.Background(), "ws1", c, kinds, 2)
	if err != nil {
		t.Fatal(err)
	}
	wantDeps := []string{a, b}
	sort.Strings(wantDeps)
	if strings.Join(deps, ",") != strings.Join(wantDeps, ",") {
		t.Errorf("dependents of the callee at depth 2 = %v, want %v", deps, wantDeps)
	}
	imp, err := svc.Impact(context.Background(), "ws1", a, kinds, 2)
	if err != nil {
		t.Fatal(err)
	}
	wantImp := []string{b, c}
	sort.Strings(wantImp)
	if strings.Join(imp, ",") != strings.Join(wantImp, ",") {
		t.Errorf("impact of the caller at depth 2 = %v, want %v", imp, wantImp)
	}
}

func TestKtResolve_SingleFileEntryPointKeepsWorking(t *testing.T) {
	src := []byte("package com.acme.a\n\nclass Caller(private val g: Gate) {\n    fun f() {\n        g.due()\n    }\n}\n")
	res, err := extractor.NewKotlinTSFileExtractor().ExtractFile("a/Caller.kt", src, "ws1")
	if err != nil {
		t.Fatal(err)
	}
	if ktExactRel(res, "a/Caller.Caller.f", "g.due", domainmap.RelationKindCalls) == nil {
		t.Errorf("with only its own file the call stays as written; got %v", ktSummaries(res))
	}
}
