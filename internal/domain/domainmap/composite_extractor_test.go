package domainmap_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

func ent(t *testing.T, fqn, file string) domainmap.CodeEntity {
	t.Helper()
	e, err := domainmap.NewCodeEntity(fqn, domainmap.EntityKindStruct, fqn, "p", file, 1, "ws", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func rel(t *testing.T, from, to string) domainmap.Relation {
	t.Helper()
	r, err := domainmap.NewRelation(from, to, domainmap.RelationKindImports, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func keys(res domainmap.ExtractResult) []string {
	out := []string{}
	for _, e := range res.Entities {
		out = append(out, "E "+e.FQN+" "+e.File)
	}
	for _, r := range res.Relations {
		out = append(out, fmt.Sprintf("R %s->%s", r.From, r.To))
	}
	return out
}

// A mixed run gives the union of the separate runs. An absent language adds nothing. A shared FQN or edge
// appears once, and the delegate first in name order wins.
func TestCompositeExtractor_MixedRunIsUnionOfSeparateRuns(t *testing.T) {
	delegates := map[string]domainmap.Extractor{
		"java": &fakeExtractor{result: domainmap.ExtractResult{
			Entities:  []domainmap.CodeEntity{ent(t, "a.Order", "Order.java"), ent(t, "a.Shared", "Shared.java")},
			Relations: []domainmap.Relation{rel(t, "a", "b")},
		}},
		"go": &fakeExtractor{result: domainmap.ExtractResult{
			Entities:  []domainmap.CodeEntity{ent(t, "a.Shared", "shared.go")},
			Relations: []domainmap.Relation{rel(t, "a", "b"), rel(t, "c", "d")},
		}},
		"rust": &fakeExtractor{},
	}
	ce := domainmap.NewCompositeExtractor(delegates)
	got, err := ce.Extract(context.Background(), domainmap.ExtractOptions{Root: "."})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"E a.Shared shared.go", "E a.Order Order.java", "R a->b", "R c->d"}
	if !reflect.DeepEqual(keys(got), want) {
		t.Errorf("mixed run:\n got  %q\n want %q", keys(got), want)
	}

	union := map[string]bool{}
	for _, lang := range ce.Languages() {
		res, err := ce.Extract(context.Background(), domainmap.ExtractOptions{Root: ".", Language: lang})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range res.Entities {
			union["E "+e.FQN] = true
		}
		for _, r := range res.Relations {
			union[fmt.Sprintf("R %s->%s", r.From, r.To)] = true
		}
	}
	mixed := map[string]bool{}
	for _, e := range got.Entities {
		mixed["E "+e.FQN] = true
	}
	for _, r := range got.Relations {
		mixed[fmt.Sprintf("R %s->%s", r.From, r.To)] = true
	}
	if !reflect.DeepEqual(mixed, union) {
		t.Errorf("mixed run %v is not the union of the separate runs %v", mixed, union)
	}
}

// A delegate error fails the whole run, names the language and keeps the cause. No partial map is returned.
func TestCompositeExtractor_DelegateErrorNamesLanguageAndGivesNoPartialMap(t *testing.T) {
	cause := errors.New("parse failed")
	ce := domainmap.NewCompositeExtractor(map[string]domainmap.Extractor{
		"go":     &fakeExtractor{result: domainmap.ExtractResult{Entities: []domainmap.CodeEntity{ent(t, "x", "x.go")}}},
		"kotlin": &fakeExtractor{err: cause},
	})
	got, err := ce.Extract(context.Background(), domainmap.ExtractOptions{Root: "."})
	if !errors.Is(err, cause) {
		t.Fatalf("expected the delegate cause, got %v", err)
	}
	if want := "domainmap: kotlin extractor: parse failed"; err.Error() != want {
		t.Errorf("error text %q, want %q", err.Error(), want)
	}
	if len(got.Entities) != 0 || len(got.Relations) != 0 {
		t.Errorf("a failed run must give no partial map, got %d entities", len(got.Entities))
	}
}

func TestCompositeExtractor_LanguagesAreSorted(t *testing.T) {
	ce := domainmap.NewCompositeExtractor(map[string]domainmap.Extractor{
		"yaml": &fakeExtractor{}, "java": &fakeExtractor{}, "go": &fakeExtractor{},
	})
	got := ce.Languages()
	if !sort.StringsAreSorted(got) || len(got) != 3 {
		t.Errorf("Languages() = %v", got)
	}
}
