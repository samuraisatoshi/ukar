package extractor

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Exact expectations of the Java fixtures (CD-DOMAINMAP-JAVA). The regex and the tree-sitter extractors share
// them; only the tree-sitter extractor adds the calls of javaMavenCalls and javaGradleCalls.

var javaMavenEntities = []string{
	"com.acme.shop package 1-1 BaseEntity.java",
	"com.acme.shop.BaseEntity struct 3-4 BaseEntity.java",
	"com.acme.shop.Money struct 3-7 Money.java",
	"com.acme.shop.Money.total method 4-6 Money.java",
	"com.acme.shop.Order struct 8-30 Order.java",
	"com.acme.shop.Order.Item struct 27-29 Order.java",
	"com.acme.shop.Order.Item.qty method 28-28 Order.java",
	"com.acme.shop.Order.Order method 11-13 Order.java",
	"com.acme.shop.Order.subtotal method 20-23 Order.java",
	"com.acme.shop.Order.tax method 25-25 Order.java",
	"com.acme.shop.Order.total method 16-18 Order.java",
	"com.acme.shop.Priced interface 3-5 Priced.java",
	"com.acme.shop.Priced.total method 4-4 Priced.java",
	"com.acme.shop.Status struct 3-10 Status.java",
	"com.acme.shop.Status.total method 7-9 Status.java",
	"com.acme.shop.pricing package 1-1 PriceRule.java",
	"com.acme.shop.pricing.PriceRule struct 3-7 PriceRule.java",
	"com.acme.shop.pricing.PriceRule.apply method 4-6 PriceRule.java",
}

var javaMavenRelations = []string{
	"com.acme.shop -imports-> com.acme.shop.pricing",
	"com.acme.shop -imports-> com.acme.shop.pricing.PriceRule",
	"com.acme.shop -imports-> java.util.List",
	"com.acme.shop.Money -implements-> com.acme.shop.Priced",
	"com.acme.shop.Money.total -references-> com.acme.shop.Money",
	"com.acme.shop.Order -embeds-> com.acme.shop.BaseEntity",
	"com.acme.shop.Order -implements-> com.acme.shop.Priced",
	"com.acme.shop.Order -implements-> java.io.Serializable",
	"com.acme.shop.Order.Item.qty -references-> com.acme.shop.Order.Item",
	"com.acme.shop.Order.Order -references-> com.acme.shop.Order",
	"com.acme.shop.Order.subtotal -references-> com.acme.shop.Order",
	"com.acme.shop.Order.tax -references-> com.acme.shop.Order",
	"com.acme.shop.Order.total -references-> com.acme.shop.Order",
	"com.acme.shop.Priced -embeds-> java.lang.Comparable",
	"com.acme.shop.Priced.total -references-> com.acme.shop.Priced",
	"com.acme.shop.Status -implements-> com.acme.shop.Priced",
	"com.acme.shop.Status.total -references-> com.acme.shop.Status",
	"com.acme.shop.pricing.PriceRule.apply -references-> com.acme.shop.pricing.PriceRule",
}

var javaMavenCalls = []string{
	"com.acme.shop.Order.total -calls-> com.acme.shop.Order.subtotal",
	"com.acme.shop.Order.total -calls-> com.acme.shop.Order.tax",
	"com.acme.shop.Order.total -calls-> com.acme.shop.pricing.PriceRule.apply",
}

// The Gradle fixture holds a source package named build, which stays, and a build output folder beside
// build.gradle.kts, which goes.
var javaGradleEntities = []string{
	"com.acme.build package 1-1 Tool.java",
	"com.acme.build.Tool struct 3-10 Tool.java",
	"com.acme.build.Tool.helper method 8-9 Tool.java",
	"com.acme.build.Tool.run method 4-6 Tool.java",
}

var javaGradleRelations = []string{
	"com.acme.build.Tool.helper -references-> com.acme.build.Tool",
	"com.acme.build.Tool.run -references-> com.acme.build.Tool",
}

var javaGradleCalls = []string{"com.acme.build.Tool.run -calls-> com.acme.build.Tool.helper"}

func javaFixture(t *testing.T, name string) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("testdata", "java", name))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func javaRun(t *testing.T, ext domainmap.Extractor, root string) domainmap.ExtractResult {
	t.Helper()
	res, err := ext.Extract(context.Background(), domainmap.ExtractOptions{Root: root, WorkspaceID: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func javaEntityKeys(res domainmap.ExtractResult) []string {
	out := make([]string, 0, len(res.Entities))
	for _, e := range res.Entities {
		out = append(out, fmt.Sprintf("%s %s %d-%d %s", e.FQN, e.Kind, e.Line, e.EndLine, filepath.Base(e.File)))
	}
	sort.Strings(out)
	return out
}

// javaRelationKeys gives the relations whose kind is in kinds, or all relations when kinds is empty.
func javaRelationKeys(res domainmap.ExtractResult, kinds ...domainmap.RelationKind) []string {
	out := []string{}
	for _, r := range res.Relations {
		if len(kinds) == 0 || containsKind(kinds, r.Kind) {
			out = append(out, fmt.Sprintf("%s -%s-> %s", r.From, r.Kind, r.To))
		}
	}
	sort.Strings(out)
	return out
}

func containsKind(kinds []domainmap.RelationKind, k domainmap.RelationKind) bool {
	for _, x := range kinds {
		if x == k {
			return true
		}
	}
	return false
}

func sorted(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	sort.Strings(out)
	return out
}

func assertKeys(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got  %q\n want %q", what, got, want)
	}
}

func TestJavaRegex_MavenFixtureIsExact(t *testing.T) {
	res := javaRun(t, NewJavaRegexExtractor(), javaFixture(t, "maven"))
	assertKeys(t, "entities", javaEntityKeys(res), sorted(javaMavenEntities))
	assertKeys(t, "relations", javaRelationKeys(res), sorted(javaMavenRelations))
}

func TestJavaRegex_GradleFixtureSkipsOutputAndKeepsBuildPackage(t *testing.T) {
	res := javaRun(t, NewJavaRegexExtractor(), javaFixture(t, "gradle"))
	assertKeys(t, "entities", javaEntityKeys(res), sorted(javaGradleEntities))
	assertKeys(t, "relations", javaRelationKeys(res), sorted(javaGradleRelations))
}

func TestJavaSkipDir_OutputFolderOnlyBesideItsBuildFile(t *testing.T) {
	maven, gradle := javaFixture(t, "maven"), javaFixture(t, "gradle")
	cases := []struct {
		parent, name string
		want         bool
	}{
		{maven, "target", true},
		{maven, "build", false},
		{gradle, "build", true},
		{gradle, "target", false},
		{filepath.Join(gradle, "src", "main", "java", "com", "acme"), "build", false},
		{maven, ".gradle", true},
		{maven, "src", false},
	}
	for _, c := range cases {
		if got := javaSkipDir(c.parent, c.name); got != c.want {
			t.Errorf("javaSkipDir(%s, %s) = %v, want %v", filepath.Base(c.parent), c.name, got, c.want)
		}
	}
}

func TestJavaExtract_MissingRootIsAnError(t *testing.T) {
	_, err := NewJavaRegexExtractor().Extract(context.Background(),
		domainmap.ExtractOptions{Root: filepath.Join(t.TempDir(), "absent"), WorkspaceID: "ws"})
	if err == nil {
		t.Fatal("a missing root must give an error, not an empty map")
	}
}

func TestJavaStripTypeAndSplitTypes(t *testing.T) {
	if got := javaStripType("Map<K, V>[]"); got != "Map" {
		t.Errorf("javaStripType = %q, want Map", got)
	}
	if got, want := javaSplitTypes("Map<K, V>, B ,"), []string{"Map<K, V>", "B"}; !reflect.DeepEqual(got, want) {
		t.Errorf("javaSplitTypes = %q, want %q", got, want)
	}
}
