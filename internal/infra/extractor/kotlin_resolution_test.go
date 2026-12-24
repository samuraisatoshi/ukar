//go:build cgo

package extractor_test

// kotlin_resolution_test.go — cross-file Kotlin call naming (CD-DOMAINMAP-KOTLIN-CALL-TARGET-FQN).
// Real tree-sitter parsing, zero mocks.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

type ktFix struct {
	t    *testing.T
	root string
}

func newKtFix(t *testing.T, files map[string]string) *ktFix {
	t.Helper()
	root := t.TempDir()
	for rel, src := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &ktFix{t: t, root: root}
}

// mod is the entity module id of a fixture file: its path without extension.
func (f *ktFix) mod(rel string) string {
	return filepath.ToSlash(filepath.Join(f.root, strings.TrimSuffix(rel, ".kt")))
}

func (f *ktFix) extract() domainmap.ExtractResult {
	f.t.Helper()
	res, err := extractor.NewKotlinTSExtractor().Extract(context.Background(),
		domainmap.ExtractOptions{Root: f.root, WorkspaceID: "ws1"})
	if err != nil {
		f.t.Fatalf("Extract: %v", err)
	}
	return res
}

func ktExactRel(res domainmap.ExtractResult, from, to string, kind domainmap.RelationKind) *domainmap.Relation {
	for i := range res.Relations {
		r := &res.Relations[i]
		if r.From == from && r.To == to && r.Kind == kind {
			return r
		}
	}
	return nil
}

func ktRelsFrom(res domainmap.ExtractResult, from string, kind domainmap.RelationKind) []string {
	var out []string
	for _, r := range res.Relations {
		if r.From == from && r.Kind == kind {
			out = append(out, r.To)
		}
	}
	return out
}

func ktSummaries(res domainmap.ExtractResult) []string { return tseRelSummaries(res.Relations) }

// assertNoDanglingPathTargets fails when a call points at a file-path-prefixed
// name that no entity carries: the old "caller's path in front" guess.
func (f *ktFix) assertNoDanglingPathTargets(res domainmap.ExtractResult) {
	f.t.Helper()
	ents := map[string]bool{}
	for _, e := range res.Entities {
		ents[e.FQN] = true
	}
	for _, r := range res.Relations {
		if r.Kind == domainmap.RelationKindCalls && strings.HasPrefix(r.To, filepath.ToSlash(f.root)) && !ents[r.To] {
			f.t.Errorf("call %s targets %s, a path-prefixed name no entity has", r.From, r.To)
		}
	}
}

func TestKtResolve_TypedPropertyAcrossFiles(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"capture/Gate.kt": "package com.acme.video\n\nclass LiveDetectionGate {\n    fun due(now: Long): Boolean = true\n}\n",
		"capture/Analysis.kt": "package com.acme.video\n\nclass LiveAnalysis(private val detectionGate: LiveDetectionGate) {\n" +
			"    fun onFrame(now: Long) {\n        detectionGate.due(now)\n    }\n" +
			"    fun replayDue(now: Long) {\n        detectionGate.due(now)\n    }\n}\n",
	})
	res := f.extract()
	want := f.mod("capture/Gate") + ".LiveDetectionGate.due"
	for _, caller := range []string{"onFrame", "replayDue"} {
		from := f.mod("capture/Analysis") + ".LiveAnalysis." + caller
		rel := ktExactRel(res, from, want, domainmap.RelationKindCalls)
		if rel == nil {
			t.Errorf("%s must call %s; got %v", caller, want, ktRelsFrom(res, from, domainmap.RelationKindCalls))
		} else if rel.Confidence != domainmap.ConfidenceInferred {
			t.Errorf("resolved call confidence = %v, want inferred", rel.Confidence)
		}
	}
	f.assertNoDanglingPathTargets(res)
}

func TestKtResolve_ReportedObjectMemberShape(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"app/video/ShelfLevels.kt":   "package com.acme.video\n\nobject ShelfLevels {\n    fun of(n: Int): Int = n\n}\n",
		"app/video/ObjectMapPlan.kt": "package com.acme.video\n\nclass ObjectMapPlan {\n    fun build() {\n        ShelfLevels.of(3)\n    }\n}\n",
	})
	res := f.extract()
	from := f.mod("app/video/ObjectMapPlan") + ".ObjectMapPlan.build"
	want := f.mod("app/video/ShelfLevels") + ".ShelfLevels.of"
	if ktExactRel(res, from, want, domainmap.RelationKindCalls) == nil {
		t.Errorf("build must call %s; got %v", want, ktRelsFrom(res, from, domainmap.RelationKindCalls))
	}
	f.assertNoDanglingPathTargets(res)
}

func TestKtResolve_DeclarationForms(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"m/Gate.kt": "package com.acme.video\n\nclass Gate(val n: Int) {\n    fun due(now: Long): Boolean = true\n}\n",
		"m/Host.kt": "package com.acme.video\n\n" +
			"class Host(private val ctorGate: Gate, plain: Gate) {\n" +
			"    private val fieldGate: Gate = Gate(1)\n" +
			"    private val initGate = Gate(2)\n" +
			"    fun viaCtor() {\n        ctorGate.due(0)\n    }\n" +
			"    fun viaField() {\n        fieldGate.due(0)\n    }\n" +
			"    fun viaInit() {\n        initGate.due(0)\n    }\n" +
			"    fun viaParam(p: Gate) {\n        p.due(0)\n    }\n" +
			"    fun viaLocalTyped() {\n        val g: Gate = Gate(3)\n        g.due(0)\n    }\n" +
			"    fun viaLocalInit() {\n        val g = Gate(4)\n        g.due(0)\n    }\n" +
			"    fun viaThis() {\n        this.ctorGate.due(0)\n    }\n" +
			"    fun viaNullable(p: Gate?) {\n        p?.due(0)\n    }\n" +
			"    fun viaPlain() {\n        plain.due(0)\n    }\n" +
			"    fun own() {\n        helper()\n    }\n" +
			"    fun helper() {\n    }\n" +
			"    fun make() {\n        Gate(5)\n    }\n}\n",
	})
	res := f.extract()
	host := f.mod("m/Host") + ".Host."
	due := f.mod("m/Gate") + ".Gate.due"
	for _, fn := range []string{"viaCtor", "viaField", "viaInit", "viaParam", "viaLocalTyped", "viaLocalInit", "viaThis", "viaNullable"} {
		if ktExactRel(res, host+fn, due, domainmap.RelationKindCalls) == nil {
			t.Errorf("%s must call %s; got %v", fn, due, ktRelsFrom(res, host+fn, domainmap.RelationKindCalls))
		}
	}
	if ktExactRel(res, host+"own", host+"helper", domainmap.RelationKindCalls) == nil {
		t.Errorf("own must call the member helper; got %v", ktRelsFrom(res, host+"own", domainmap.RelationKindCalls))
	}
	if ktExactRel(res, host+"make", f.mod("m/Gate")+".Gate", domainmap.RelationKindCalls) == nil {
		t.Errorf("make must call the constructor of Gate; got %v", ktRelsFrom(res, host+"make", domainmap.RelationKindCalls))
	}
	// A constructor parameter without val/var is not a property: not visible in a method.
	if ktExactRel(res, host+"viaPlain", "plain.due", domainmap.RelationKindCalls) == nil {
		t.Errorf("viaPlain must stay unresolved as written; got %v", ktRelsFrom(res, host+"viaPlain", domainmap.RelationKindCalls))
	}
	f.assertNoDanglingPathTargets(res)
}

func TestKtResolve_ImportsAliasAndStar(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"core/Gate.kt":   "package com.acme.core\n\nclass Gate {\n    fun due() {\n    }\n}\n\nclass Util {\n    companion object {\n        fun run() {\n        }\n    }\n}\n",
		"app/Screen.kt":  "package com.acme.app\n\nimport com.acme.core.Gate\nimport com.acme.core.Util as U\n\nclass Screen(private val gate: Gate) {\n    fun a() {\n        gate.due()\n    }\n    fun b() {\n        U.run()\n    }\n}\n",
		"app/Starred.kt": "package com.acme.app\n\nimport com.acme.core.*\n\nclass Starred {\n    fun c(g: Gate) {\n        g.due()\n    }\n}\n",
	})
	res := f.extract()
	due := f.mod("core/Gate") + ".Gate.due"
	run := f.mod("core/Gate") + ".Util.run"
	for _, c := range []struct{ from, to string }{
		{f.mod("app/Screen") + ".Screen.a", due},
		{f.mod("app/Screen") + ".Screen.b", run},
		{f.mod("app/Starred") + ".Starred.c", due},
	} {
		if ktExactRel(res, c.from, c.to, domainmap.RelationKindCalls) == nil {
			t.Errorf("%s must call %s; got %v", c.from, c.to, ktRelsFrom(res, c.from, domainmap.RelationKindCalls))
		}
	}
}

func TestKtResolve_TopLevelFunctions(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"util/Helpers.kt": "package com.acme.util\n\nfun fmt(x: Int): String = \"\"\n",
		"util/Other.kt":   "package com.acme.util\n\nfun twice(x: Int) {\n    fmt(x)\n}\n",
		"app/Use.kt":      "package com.acme.app\n\nimport com.acme.util.fmt\n\nfun use() {\n    fmt(1)\n}\n",
	})
	res := f.extract()
	fmtFn := f.mod("util/Helpers") + ".fmt"
	for _, from := range []string{f.mod("util/Other") + ".twice", f.mod("app/Use") + ".use"} {
		if ktExactRel(res, from, fmtFn, domainmap.RelationKindCalls) == nil {
			t.Errorf("%s must call %s; got %v", from, fmtFn, ktRelsFrom(res, from, domainmap.RelationKindCalls))
		}
	}
}

func TestKtResolve_OverloadsPointAtOneNameLevelEntity(t *testing.T) {
	f := newKtFix(t, map[string]string{
		"p/Levels.kt": "package com.acme.p\n\nobject ShelfLevels {\n    fun of(n: Int): Int = n\n    fun of(s: String): Int = 0\n}\n",
		"p/Plan.kt":   "package com.acme.p\n\nclass Plan {\n    fun a() {\n        ShelfLevels.of(1)\n    }\n    fun b() {\n        ShelfLevels.of(\"x\")\n    }\n}\n",
	})
	res := f.extract()
	want := f.mod("p/Levels") + ".ShelfLevels.of"
	for _, fn := range []string{"a", "b"} {
		from := f.mod("p/Plan") + ".Plan." + fn
		if ktExactRel(res, from, want, domainmap.RelationKindCalls) == nil {
			t.Errorf("%s must call the single entity %s; got %v", fn, want, ktRelsFrom(res, from, domainmap.RelationKindCalls))
		}
	}
	n := 0
	for _, e := range res.Entities {
		if e.FQN == want {
			n++
		}
	}
	if n != 1 {
		t.Errorf("want exactly one entity %s, got %d", want, n)
	}
}
