package secsurfaceapp

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
	secsurfaceinfra "github.com/samuraisatoshi/ukar/internal/infra/secsurface"
)

func defaultTBox(t *testing.T) icg.TBox {
	t.Helper()
	tb, err := DefaultTBox()
	if err != nil {
		t.Fatalf("tbox: %v", err)
	}
	return tb
}

func TestDefaultOntologyLoads(t *testing.T) {
	rs, err := loadWithPacks(t, defaultTBox(t), DefaultSources())
	if err != nil {
		t.Fatalf("the embedded ontology must load: %v", err)
	}
	if len(rs.Checks()) != 26 || len(rs.Hash()) != 64 || rs.TBoxHash() == "" { // 6 core-surface + 7 genome + 2 rtdb + 3 firestore + 3 storage + 2 attack-paths + 3 leak-and-privacy
		t.Errorf("checks=%v hash=%q tbox=%q", rs.Checks(), rs.Hash(), rs.TBoxHash())
	}
}

// withRules gives default sources whose rule file has the extra text appended under rules:.
func withRules(extra string) Sources {
	src := DefaultSources()
	src.Rules = append(append([]byte{}, src.Rules...), []byte(extra)...)
	return src
}

func TestCompileRejects(t *testing.T) {
	cases := map[string]struct{ extra, want string }{
		"unknown class": {`  - {id: x1, head: {pred: derived, name: d1}, body: [{pred: class, name: no_such_class}]}
`, "unknown class"},
		"unknown relation": {`  - {id: x2, head: {pred: derived, name: d2}, body: [{pred: rel, name: no_such_rel}]}
`, "unknown relation class"},
		"no head": {`  - {id: x3, body: [{pred: class, name: datastore}]}
`, "has no head"},
		"unknown fact": {`  - {id: x4, head: {pred: derived, name: d4}, body: [{pred: fact, name: no_such_fact, value: a}]}
`, "unknown fact"},
		"unknown fact value": {`  - {id: x5, head: {pred: derived, name: d5}, body: [{pred: fact, name: exposure, value: public}]}
`, "has no value"},
		"derived with no rule": {`  - {id: x6, head: {pred: derived, name: d6}, body: [{pred: derived, name: never_defined}]}
`, "head of no rule"},
		"unstratified negation": {`  - {id: x7, head: {pred: derived, name: p}, body: [{pred: derived, name: q, not: true}]}
  - {id: x8, head: {pred: derived, name: q}, body: [{pred: derived, name: p, not: true}]}
`, "not stratified"},
		"check in a body": {`  - {id: x9, head: {pred: derived, name: d9}, body: [{pred: check, name: client-app-auth}]}
`, "must be class, fact, rel or derived"},
	}
	for name, c := range cases {
		_, err := loadWithPacks(t, defaultTBox(t), withRules(c.extra))
		if !errors.Is(err, secsurface.ErrOntologyInvalid) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want ErrOntologyInvalid with %q, got %v", name, c.want, err)
		}
	}
}

// TestPositiveRecursionIsStratified: recursion without negation is allowed.
func TestPositiveRecursionIsStratified(t *testing.T) {
	extra := `  - {id: y1, head: {pred: derived, name: p}, body: [{pred: derived, name: q}]}
  - {id: y2, head: {pred: derived, name: q}, body: [{pred: derived, name: p}]}
  - {id: y3, head: {pred: derived, name: q}, body: [{pred: fact, name: exposure, value: internet}]}
`
	if _, err := loadWithPacks(t, defaultTBox(t), withRules(extra)); err != nil {
		t.Errorf("positive recursion must compile: %v", err)
	}
}

func TestIsACycleIsRejected(t *testing.T) {
	tb := defaultTBox(t)
	classes := map[string]icg.TBoxClass{}
	for k, v := range tb.Classes {
		classes[k] = v
	}
	classes["resource"] = icg.TBoxClass{Parent: "datastore", Abstract: true}
	tb.Classes = classes
	_, err := loadWithPacks(t, tb, DefaultSources())
	if !errors.Is(err, secsurface.ErrOntologyInvalid) || !strings.Contains(err.Error(), "tbox") {
		t.Errorf("an is_a cycle must be refused, got %v", err)
	}
}

func TestReferencePinAndUse(t *testing.T) {
	src := DefaultSources()
	src.Refs = append(append([]byte{}, src.Refs...), []byte("\n")...)
	if _, err := loadWithPacks(t, defaultTBox(t), src); err == nil || !strings.Contains(err.Error(), "does not equal the pin") {
		t.Errorf("a changed reference file must be refused, got %v", err)
	}
	// A ref that no check uses is refused, even with a correct pin.
	src = DefaultSources()
	src.Refs = []byte(strings.Replace(string(src.Refs), "      AC-3: Access Enforcement\n", "      AC-3: Access Enforcement\n      AC-99: Not used\n", 1))
	sum := sha256.Sum256(src.Refs)
	src.RefsPin = hex.EncodeToString(sum[:])
	if _, err := loadWithPacks(t, defaultTBox(t), src); err == nil || !strings.Contains(err.Error(), "no check uses it") {
		t.Errorf("an unused ref must be refused, got %v", err)
	}
	// A check ref that is not in the file is refused.
	packs := defaultPacks(t)
	for i := range packs.Packs {
		if c, ok := packs.Packs[i].Checks["client-app-auth"]; ok {
			c.Refs = append(append([]string{}, c.Refs...), "cwe/CWE-79")
			packs.Packs[i].Checks["client-app-auth"] = c
		}
	}
	if _, err := LoadOntology(defaultTBox(t), DefaultSources(), packs); err == nil || !strings.Contains(err.Error(), "not in the pinned reference file") {
		t.Errorf("an unknown ref must be refused, got %v", err)
	}
}

// defaultPacks loads config/security-surface through the infra loader.
func defaultPacks(t *testing.T) secsurface.PackSet {
	t.Helper()
	tb := defaultTBox(t)
	set, err := secsurfaceinfra.NewDirPackLoader(filepath.Join("..", "..", "..", secsurfaceinfra.DefaultPackDir), tb.KnownClass).Load()
	if err != nil {
		t.Fatalf("packs: %v", err)
	}
	return set
}

func loadWithPacks(t *testing.T, tb icg.TBox, src Sources) (secsurface.RuleSet, error) {
	t.Helper()
	return LoadOntology(tb, src, defaultPacks(t))
}
