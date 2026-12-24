//go:build integration

package postgres_test

// Store rules of CD-DOMAINMAP-INVARIANTS T06. Model and dev faults m1 to m3:
// obsidian-vault/13-Formal-Specs/CD-DOMAINMAP-INVARIANTS-SYNC/report.md.

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

type syncStore struct {
	t    *testing.T
	pool *pgxpool.Pool
	uow  *postgres.PgUnitOfWork
	ws   string
}

func newSyncStore(t *testing.T, ws string) *syncStore {
	t.Helper()
	pool := confBoot(t)
	return &syncStore{t: t, pool: pool, uow: postgres.NewPgUnitOfWork(pool), ws: ws}
}

func (s *syncStore) fn(fqn, file string) domainmap.CodeEntity {
	e, err := domainmap.NewCodeEntity(fqn, domainmap.EntityKindFunc, fqn, "pkg", file, 1, s.ws, "", nil)
	if err != nil {
		s.t.Fatalf("entity %q: %v", fqn, err)
	}
	return e
}

func (s *syncStore) call(from, to string) domainmap.Relation {
	return testRelation(s.ws, from, to, domainmap.RelationKindCalls)
}

// run persists one full scope run. The file list is the set of entity files, as AnalyzeService builds it.
func (s *syncStore) run(scopeKey string, ents []domainmap.CodeEntity, rels []domainmap.Relation) {
	s.t.Helper()
	var files []string
	seen := map[string]bool{}
	for _, e := range ents {
		if !seen[e.File] {
			seen[e.File] = true
			files = append(files, e.File)
		}
	}
	scope := domainmap.ScopeState{WorkspaceID: s.ws, ScopeKey: scopeKey, LastMode: domainmap.ExtractModeSyntax, FileList: files}
	if err := s.uow.Persist(context.Background(), ents, rels, scopeSnapshot(s.ws), scope); err != nil {
		s.t.Fatalf("persist scope %q: %v", scopeKey, err)
	}
}

func (s *syncStore) strings(q string) []string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), q, s.ws)
	if err != nil {
		s.t.Fatalf("query %q: %v", q, err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			s.t.Fatalf("scan: %v", err)
		}
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func (s *syncStore) fqns() []string {
	return s.strings(`SELECT fqn FROM dm_entities WHERE workspace_id = $1`)
}

func (s *syncStore) edges() []string {
	return s.strings(`SELECT from_fqn || '->' || to_fqn FROM dm_relations WHERE workspace_id = $1`)
}

func wantStrings(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: want %v, got %v", what, want, got)
	}
}

// m1: a full run that finds no entity clears its scope.
func TestUoWSync_EmptyRunClearsTheScope(t *testing.T) {
	s := newSyncStore(t, "ws-sync-m1")
	a, b := s.fn("p.A", "/r/f1.go"), s.fn("p.B", "/r/f2.go")
	s.run("s", []domainmap.CodeEntity{a, b}, []domainmap.Relation{s.call("p.A", "p.B")})
	s.run("s", nil, nil)
	wantStrings(t, "entities", s.fqns())
	wantStrings(t, "relations", s.edges())
}

// m1 variant: a deleted function in a file that stays is removed.
func TestUoWSync_DeletedFunctionInAKeptFileGoes(t *testing.T) {
	s := newSyncStore(t, "ws-sync-m1b")
	a, b := s.fn("p.A", "/r/f1.go"), s.fn("p.B", "/r/f1.go")
	s.run("s", []domainmap.CodeEntity{a, b}, nil)
	s.run("s", []domainmap.CodeEntity{a}, nil)
	wantStrings(t, "entities", s.fqns(), "p.A")
}

// m2: the relation of a deleted call goes, while the caller stays.
func TestUoWSync_DeletedCallGoes(t *testing.T) {
	s := newSyncStore(t, "ws-sync-m2")
	a, b := s.fn("p.A", "/r/f1.go"), s.fn("p.B", "/r/f2.go")
	s.run("s", []domainmap.CodeEntity{a, b}, []domainmap.Relation{s.call("p.A", "p.B"), s.call("p.B", "p.A")})
	s.run("s", []domainmap.CodeEntity{a, b}, []domainmap.Relation{s.call("p.B", "p.A")})
	wantStrings(t, "relations", s.edges(), "p.B->p.A")
}

// m3: a relation to a deleted callee goes, also when its caller is in another scope.
func TestUoWSync_DeletedCalleeLeavesNoDanglingRelation(t *testing.T) {
	s := newSyncStore(t, "ws-sync-m3")
	a, b := s.fn("p.A", "/a/f1.go"), s.fn("p.B", "/b/f2.go")
	s.run("sa", []domainmap.CodeEntity{a}, []domainmap.Relation{s.call("p.A", "p.B")})
	s.run("sb", []domainmap.CodeEntity{b}, nil)
	s.run("sb", nil, nil)
	wantStrings(t, "entities", s.fqns(), "p.A")
	wantStrings(t, "relations", s.edges())
}

// An external callee (stdlib, third party) never has an entity, and its relation stays.
func TestUoWSync_ExternalCalleeStays(t *testing.T) {
	s := newSyncStore(t, "ws-sync-ext")
	a := s.fn("p.A", "/r/f1.go")
	s.run("s", []domainmap.CodeEntity{a}, []domainmap.Relation{s.call("p.A", "fmt.Println")})
	s.run("s", []domainmap.CodeEntity{a}, []domainmap.Relation{s.call("p.A", "fmt.Println")})
	wantStrings(t, "relations", s.edges(), "p.A->fmt.Println")
}

// A run of one scope does not touch the rows of a scope with other files.
func TestUoWSync_OtherScopeRowsStay(t *testing.T) {
	s := newSyncStore(t, "ws-sync-other")
	a, b := s.fn("p.A", "/a/f1.go"), s.fn("p.B", "/b/f2.go")
	s.run("sa", []domainmap.CodeEntity{a}, []domainmap.Relation{s.call("p.A", "fmt.Println")})
	s.run("sb", []domainmap.CodeEntity{b}, []domainmap.Relation{s.call("p.B", "p.A")})
	s.run("sb", nil, nil)
	wantStrings(t, "entities", s.fqns(), "p.A")
	wantStrings(t, "relations", s.edges(), "p.A->fmt.Println")
}

// Nested scopes, as in the model: the inner run replaces the rows of the shared file.
func TestUoWSync_NestedScopeReplacesSharedFile(t *testing.T) {
	s := newSyncStore(t, "ws-sync-nested")
	a, b, c := s.fn("p.A", "/r/f1.go"), s.fn("p.B", "/r/f1.go"), s.fn("p.C", "/r/sub/f2.go")
	s.run("outer", []domainmap.CodeEntity{a, b, c}, []domainmap.Relation{s.call("p.A", "p.B"), s.call("p.C", "p.A")})
	s.run("inner", []domainmap.CodeEntity{a}, nil)
	wantStrings(t, "entities", s.fqns(), "p.A", "p.C")
	wantStrings(t, "relations", s.edges(), "p.C->p.A")
}

// An entity that moves to another scope keeps no stale relation after both scopes run again.
func TestUoWSync_MovedCallerKeepsOnlyItsNewCalls(t *testing.T) {
	s := newSyncStore(t, "ws-sync-move")
	a, b := s.fn("p.A", "/a/f1.go"), s.fn("p.B", "/b/f2.go")
	s.run("sa", []domainmap.CodeEntity{a}, []domainmap.Relation{s.call("p.A", "fmt.Println")})
	s.run("sb", []domainmap.CodeEntity{b, s.fn("p.A", "/b/f3.go")}, []domainmap.Relation{s.call("p.A", "p.B")})
	s.run("sa", nil, nil) // the edit changed a file of sa, so sa runs again
	wantStrings(t, "entities", s.fqns(), "p.A", "p.B")
	wantStrings(t, "relations", s.edges(), "p.A->p.B")
}

type failingExtractor struct{}

var errExtractorDown = errors.New("extractor down")

func (failingExtractor) Extract(context.Context, domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	return domainmap.ExtractResult{}, errExtractorDown
}

// A failed extractor run changes no row.
func TestUoWSync_FailedRunChangesNoRow(t *testing.T) {
	s := newSyncStore(t, "ws-sync-fail")
	key := domainmap.ComputeScopeKey("/r", "go", domainmap.ExtractModeSyntax)
	a, b := s.fn("p.A", "/r/f1.go"), s.fn("p.B", "/r/f2.go")
	s.run(key, []domainmap.CodeEntity{a, b}, []domainmap.Relation{s.call("p.A", "p.B")})
	svc := dmapp.NewAnalyzeService(failingExtractor{}, s.uow, dmapp.Config{})
	_, err := svc.Analyze(context.Background(), domainmap.ExtractOptions{Root: "/r", Language: "go", WorkspaceID: s.ws})
	if !errors.Is(err, errExtractorDown) {
		t.Fatalf("analyze: want the extractor error, got %v", err)
	}
	wantStrings(t, "entities", s.fqns(), "p.A", "p.B")
	wantStrings(t, "relations", s.edges(), "p.A->p.B")
}
