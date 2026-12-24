//go:build cgo

package extractor

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

func TestJavaTS_MavenFixtureIsExactWithCalls(t *testing.T) {
	res := javaRun(t, NewJavaTSExtractor(), javaFixture(t, "maven"))
	assertKeys(t, "entities", javaEntityKeys(res), sorted(javaMavenEntities))
	assertKeys(t, "relations", javaRelationKeys(res), sorted(javaMavenRelations, javaMavenCalls))
}

func TestJavaTS_GradleFixtureIsExactWithCalls(t *testing.T) {
	res := javaRun(t, NewJavaTSExtractor(), javaFixture(t, "gradle"))
	assertKeys(t, "entities", javaEntityKeys(res), sorted(javaGradleEntities))
	assertKeys(t, "relations", javaRelationKeys(res), sorted(javaGradleRelations, javaGradleCalls))
}

// The two builds give the same entities and the same structural relations on each fixture. Only calls differ.
func TestJava_RegexAndTreeSitterAgreeOnEntitiesAndStructure(t *testing.T) {
	structural := []domainmap.RelationKind{
		domainmap.RelationKindImports, domainmap.RelationKindEmbeds,
		domainmap.RelationKindImplements, domainmap.RelationKindReferences,
	}
	for _, name := range []string{"maven", "gradle"} {
		root := javaFixture(t, name)
		ts, rx := javaRun(t, NewJavaTSExtractor(), root), javaRun(t, NewJavaRegexExtractor(), root)
		assertKeys(t, name+" entities", javaEntityKeys(rx), javaEntityKeys(ts))
		assertKeys(t, name+" structural relations", javaRelationKeys(rx, structural...), javaRelationKeys(ts, structural...))
		if calls := javaRelationKeys(rx, domainmap.RelationKindCalls); len(calls) != 0 {
			t.Errorf("%s: the regex extractor must give no calls, got %q", name, calls)
		}
	}
}
