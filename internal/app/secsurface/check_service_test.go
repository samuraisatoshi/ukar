package secsurfaceapp

import (
	"context"
	"fmt"
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	secsurfaceinfra "github.com/samuraisatoshi/ukar/internal/infra/secsurface"
)

type dirOpener string

func (d dirOpener) Open(context.Context, string) (TreeReader, error) {
	return secsurfaceinfra.NewGitTreeReader(string(d)), nil
}

type memReports map[string][]byte

func (m memReports) Save(_ context.Context, rep secsurface.Report, raw []byte) error {
	if old, ok := m[rep.Key]; ok && string(old) != string(raw) {
		return fmt.Errorf("key %s stored with another report", rep.Key)
	}
	m[rep.Key] = raw
	return nil
}
func (m memReports) Get(_ context.Context, key string) ([]byte, bool, error) {
	b, ok := m[key]
	return b, ok, nil
}

func checkService(t *testing.T, dir string, ents fakeEntities, reports memReports) *CheckService {
	t.Helper()
	tb := defaultTBox(t)
	packs := defaultPacks(t)
	rs, err := LoadOntology(tb, DefaultSources(), packs)
	if err != nil {
		t.Fatal(err)
	}
	res, err := NewStackResolver(fakeStack{workspace.StackReading{VocabHash: "v"}}, fakeTypes{entities: []string{"service"}}, packs, realStackVocab(t))
	if err != nil {
		t.Fatal(err)
	}
	pol := fakePolicies{results: []icgapp.EnvRuleResult{rr("prod", "api", "p", true, false)}, entities: len(ents), active: map[string]bool{"p": true}}
	svc, err := NewCheckService(CheckDeps{Resolver: res, Trees: dirOpener(dir), Reports: reports, Policies: pol, Scans: fakeScans{},
		Entities: ents, Rules: rs, TBox: tb, Packs: packs})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// TestCheckIsDeterministicAndSaved: two runs on the same commit give the same key and the same bytes.
func TestCheckIsDeterministicAndSaved(t *testing.T) {
	dir, sha := fixtureRepo(t, map[string]string{"go.mod": "module x\n", "firebase.json": "{}"})
	ents := fakeEntities{ent("api", "service", map[string]any{"exposure": "internet", "public_invoker": true, "auth_mode": "iam"})}
	reports := memReports{}
	svc := checkService(t, dir, ents, reports)
	a, err := svc.Check(context.Background(), "WS", sha[:10])
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	b, err := checkService(t, dir, ents, reports).Check(context.Background(), "WS", "HEAD")
	if err != nil {
		t.Fatalf("second check: %v", err)
	}
	if a.Key != b.Key || len(reports) != 1 || a.Commit != sha {
		t.Fatalf("keys %s %s reports %d commit %s", a.Key, b.Key, len(reports), a.Commit)
	}
	if a.Ref != RefPrefix+a.Key || a.Summary.Clean {
		t.Errorf("ref or clean: %+v", a)
	}
	if !containsStr(a.Failing, "critical no-unauthenticated-public-invoke") {
		t.Errorf("the public invoker check must fail: %v", a.Failing)
	}
	raw, err := svc.Report(context.Background(), a.Key)
	if err != nil || !strings.Contains(string(raw), `"commit":"`+sha+`"`) {
		t.Errorf("report: %v", err)
	}
	if _, err := svc.Report(context.Background(), "absent"); err == nil {
		t.Errorf("an absent key must be an error")
	}
}

// TestStoredStateChangesTheKey: the same commit with other entity metadata gives another key.
func TestStoredStateChangesTheKey(t *testing.T) {
	dir, sha := fixtureRepo(t, map[string]string{"go.mod": "module x\n"})
	open := fakeEntities{ent("api", "service", map[string]any{"exposure": "internet", "public_invoker": true})}
	closed := fakeEntities{ent("api", "service", map[string]any{"exposure": "internal", "public_invoker": false})}
	reports := memReports{}
	a, err := checkService(t, dir, open, reports).Check(context.Background(), "WS", sha)
	if err != nil {
		t.Fatal(err)
	}
	b, err := checkService(t, dir, closed, reports).Check(context.Background(), "WS", sha)
	if err != nil {
		t.Fatal(err)
	}
	if a.Key == b.Key || len(reports) != 2 {
		t.Errorf("the evidence must change the key: %s %s", a.Key, b.Key)
	}
}

func containsStr(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
