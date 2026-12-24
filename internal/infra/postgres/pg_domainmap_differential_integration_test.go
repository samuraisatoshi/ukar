//go:build integration

package postgres_test

// Differential test of CD-DOMAINMAP-INVARIANTS T08. After each edit, the store that saw
// every run equals a fresh full build of the same tree. Traces m1 to m3:
// obsidian-vault/13-Formal-Specs/CD-DOMAINMAP-INVARIANTS-SYNC/report.md.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

type diffStep struct {
	name  string
	files map[string]string // file name to content; "" deletes the file
}

const diffGoMod = "module difftest\n\ngo 1.22\n"

func diffSteps() []diffStep {
	return []diffStep{
		{"initial tree", map[string]string{
			"a.go": "package p\n\nfunc A() { B() }\n",
			"b.go": "package p\n\nfunc B() { C() }\n\nfunc C() {}\n",
		}},
		{"m2: a deleted call", map[string]string{"a.go": "package p\n\nfunc A() {}\n"}},
		{"m3: a deleted callee", map[string]string{"b.go": "package p\n\nfunc B() {}\n"}},
		{"an added function", map[string]string{"a.go": "package p\n\nfunc A() {}\n\nfunc D() { A() }\n"}},
		{"a deleted file", map[string]string{"b.go": ""}},
		{"unchanged rows", map[string]string{}},
		{"m1: a run that finds no entity", map[string]string{"a.go": ""}},
	}
}

func applyDiffStep(t *testing.T, root string, s diffStep) {
	t.Helper()
	for name, body := range s.files {
		p := filepath.Join(root, name)
		if body == "" {
			if err := os.Remove(p); err != nil {
				t.Fatalf("%s: remove %s: %v", s.name, name, err)
			}
			continue
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatalf("%s: write %s: %v", s.name, name, err)
		}
	}
}

// diffRows reads the store of ws as sorted text rows, without the workspace id.
func diffRows(t *testing.T, pool *pgxpool.Pool, ws string) (ents, rels []string) {
	t.Helper()
	read := func(q string) []string {
		rows, err := pool.Query(context.Background(), q, ws)
		if err != nil {
			t.Fatalf("query %q: %v", q, err)
		}
		defer rows.Close()
		out := []string{}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				t.Fatalf("scan: %v", err)
			}
			out = append(out, v)
		}
		sort.Strings(out)
		return out
	}
	ents = read(`SELECT concat_ws('|', fqn, kind, name, package, file, line, content_hash, metadata::text)
FROM dm_entities WHERE workspace_id = $1`)
	rels = read(`SELECT concat_ws('|', from_fqn, to_fqn, kind, confidence, metadata::text)
FROM dm_relations WHERE workspace_id = $1`)
	return ents, rels
}

func TestDomainMapDifferential(t *testing.T) {
	pool, _, _ := dmBoot(t)
	uow := postgres.NewPgUnitOfWork(pool)
	svc := dmapp.NewAnalyzeService(extractor.NewGoExtractor(), uow, dmapp.Config{})
	ctx := context.Background()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(diffGoMod), 0o600); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	analyze := func(ws string) {
		t.Helper()
		opts := domainmap.ExtractOptions{Root: root, Language: "go", WorkspaceID: ws, Mode: domainmap.ExtractModeTypeCheck}
		if _, err := svc.Analyze(ctx, opts); err != nil {
			t.Fatalf("analyze ws=%s: %v", ws, err)
		}
	}

	const incWS = "ws-diff-incremental"
	var prevEnts, prevRels []string
	for i, s := range diffSteps() {
		applyDiffStep(t, root, s)
		analyze(incWS)
		freshWS := fmt.Sprintf("ws-diff-fresh-%d", i)
		analyze(freshWS)

		gotE, gotR := diffRows(t, pool, incWS)
		wantE, wantR := diffRows(t, pool, freshWS)
		if !reflect.DeepEqual(gotE, wantE) {
			t.Fatalf("step %d (%s): entities differ from a fresh build\n got: %v\nwant: %v", i, s.name, gotE, wantE)
		}
		if !reflect.DeepEqual(gotR, wantR) {
			t.Fatalf("step %d (%s): relations differ from a fresh build\n got: %v\nwant: %v", i, s.name, gotR, wantR)
		}
		if i == 0 && (len(gotE) == 0 || len(gotR) == 0) {
			t.Fatalf("step 0: the extractor found %d entities and %d relations: the fixture tests nothing", len(gotE), len(gotR))
		}
		if len(s.files) == 0 && (!reflect.DeepEqual(gotE, prevEnts) || !reflect.DeepEqual(gotR, prevRels)) {
			t.Fatalf("step %d (%s): a run with no edit changed rows", i, s.name)
		}
		if s.name == "m1: a run that finds no entity" && (len(gotE) != 0 || len(gotR) != 0) {
			t.Fatalf("step %d (%s): want an empty store, got %d entities and %d relations", i, s.name, len(gotE), len(gotR))
		}
		prevEnts, prevRels = gotE, gotR
	}
}
