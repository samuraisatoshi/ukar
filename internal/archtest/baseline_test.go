package archtest

import (
	"flag"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var updateBaseline = flag.Bool("update-baseline", false, "rewrite baseline.txt from the current violations")

// Every bounded context is checked. The found violations and baseline.txt are equal multisets.
func TestBaseline_MatchesEveryContext(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	mod, err := ModulePath(root)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := ReadInventory("contexts.txt")
	if err != nil {
		t.Fatal(err)
	}
	found, err := CheckContexts(root, mod, inv)
	if err != nil {
		t.Fatal(err)
	}
	if *updateBaseline {
		if err := WriteBaseline("baseline.txt", found); err != nil {
			t.Fatal(err)
		}
		t.Logf("baseline.txt rewritten with %d violations", len(found))
	}
	baseline, err := ReadBaseline("baseline.txt")
	if err != nil {
		t.Fatal(err)
	}
	added, stale := CompareBaseline(found, baseline)
	if len(added) > 0 {
		t.Errorf("%d new layer violations; fix the code, do not add them to baseline.txt:\n  %s",
			len(added), strings.Join(added, "\n  "))
	}
	if len(stale) > 0 {
		t.Errorf("%d baseline.txt lines are fixed; remove them (-update-baseline):\n  %s",
			len(stale), strings.Join(stale, "\n  "))
	}
}

// One fixed and one new violation at the same time: equal counts must not hide either change.
func TestCompareBaseline_OneFixedAndOneNewAtTheSameTime(t *testing.T) {
	baseline := []string{"R4 a.go x", "R4 b.go y"}
	found := []string{"R4 a.go x", "R3 c.go z"}
	added, stale := CompareBaseline(found, baseline)
	if !reflect.DeepEqual(added, []string{"R3 c.go z"}) || !reflect.DeepEqual(stale, []string{"R4 b.go y"}) {
		t.Errorf("added %v, stale %v; want [R3 c.go z] and [R4 b.go y]", added, stale)
	}
}

// The compare counts copies: a second copy of a key is new, and a missing copy is stale.
func TestCompareBaseline_IsAMultiset(t *testing.T) {
	added, stale := CompareBaseline([]string{"k", "k"}, []string{"k"})
	if !reflect.DeepEqual(added, []string{"k"}) || len(stale) != 0 {
		t.Errorf("two found, one listed: added %v, stale %v", added, stale)
	}
	added, stale = CompareBaseline([]string{"k"}, []string{"k", "k"})
	if len(added) != 0 || !reflect.DeepEqual(stale, []string{"k"}) {
		t.Errorf("one found, two listed: added %v, stale %v", added, stale)
	}
}

// The key has no line number, so a line shift does not change it. A file rule has "-" as its import.
func TestViolationKey_HasNoLine(t *testing.T) {
	a := Violation{Rule: "R4", File: "f.go", Line: 3, Import: "m/x"}
	b := Violation{Rule: "R4", File: "f.go", Line: 9, Import: "m/x"}
	if a.Key() != b.Key() || a.Key() != "R4 f.go m/x" {
		t.Errorf("keys %q and %q", a.Key(), b.Key())
	}
	if k := (Violation{Rule: "R5", File: "f.go", Line: 600}).Key(); k != "R5 f.go -" {
		t.Errorf("R5 key %q", k)
	}
}

func TestBaseline_WriteThenReadRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "b.txt")
	keys := []string{"R4 b.go y", "R1 a.go x"}
	if err := WriteBaseline(path, keys); err != nil {
		t.Fatal(err)
	}
	got, err := ReadBaseline(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"R1 a.go x", "R4 b.go y"}; !reflect.DeepEqual(got, want) {
		t.Errorf("round trip %v, want %v", got, want)
	}
	write(t, filepath.Dir(path), "bad.txt", "R4 only-two\n")
	if _, err := ReadBaseline(filepath.Join(filepath.Dir(path), "bad.txt")); err == nil {
		t.Error("a line with two fields must be an error")
	}
}
