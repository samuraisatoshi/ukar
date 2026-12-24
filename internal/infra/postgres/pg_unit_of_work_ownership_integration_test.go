//go:build integration

package postgres_test

// Relation ownership of CD-DOMAINMAP-RELATION-OWNERSHIP. Spec:
// obsidian-vault/12-Scope-Docs/CD-DOMAINMAP-RELATION-OWNERSHIP.md.

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// runMode persists one full run of scopeKey in mode.
func (s *syncStore) runMode(scopeKey string, mode domainmap.ExtractMode, ents []domainmap.CodeEntity, rels []domainmap.Relation) {
	s.t.Helper()
	var files []string
	seen := map[string]bool{}
	for _, e := range ents {
		if !seen[e.File] {
			seen[e.File] = true
			files = append(files, e.File)
		}
	}
	scope := domainmap.ScopeState{WorkspaceID: s.ws, ScopeKey: scopeKey, LastMode: mode, FileList: files}
	if err := s.uow.Persist(context.Background(), ents, rels, scopeSnapshot(s.ws), scope); err != nil {
		s.t.Fatalf("persist scope %q: %v", scopeKey, err)
	}
}

const (
	syn = domainmap.ExtractModeSyntax
	tc  = domainmap.ExtractModeTypeCheck
)

// The fault of the card: a syntax run finds no calls and must keep the calls of a type-check scope.
func TestUoWOwnership_SyntaxRunKeepsTypeCheckCalls(t *testing.T) {
	s := newSyncStore(t, "ws-own-keep")
	a, b := s.fn("p.A", "/r/f1.go"), s.fn("p.B", "/r/f2.go")
	s.runMode("tc", tc, []domainmap.CodeEntity{a, b}, []domainmap.Relation{s.call("p.A", "p.B")})
	s.runMode("syn", syn, []domainmap.CodeEntity{a, b}, nil)
	wantStrings(t, "relations", s.edges(), "p.A->p.B")
}

// A type-check run that loses a call deletes it, also after a syntax run of the same files.
func TestUoWOwnership_TypeCheckRunDropsALostCall(t *testing.T) {
	s := newSyncStore(t, "ws-own-drop")
	a, b := s.fn("p.A", "/r/f1.go"), s.fn("p.B", "/r/f2.go")
	s.runMode("tc", tc, []domainmap.CodeEntity{a, b}, []domainmap.Relation{s.call("p.A", "p.B")})
	s.runMode("syn", syn, []domainmap.CodeEntity{a, b}, nil)
	s.runMode("tc", tc, []domainmap.CodeEntity{a, b}, nil)
	wantStrings(t, "relations", s.edges())
}

// An edge that two scopes produce stays until the last of them stops to produce it.
func TestUoWOwnership_SharedEdgeGoesWithItsLastOwner(t *testing.T) {
	s := newSyncStore(t, "ws-own-shared")
	a, b := s.fn("p.A", "/r/f1.go"), s.fn("p.B", "/r/f2.go")
	both := []domainmap.Relation{s.call("p.A", "p.B")}
	s.runMode("tc", tc, []domainmap.CodeEntity{a, b}, both)
	s.runMode("syn", syn, []domainmap.CodeEntity{a, b}, both)
	s.runMode("syn", syn, []domainmap.CodeEntity{a, b}, nil)
	wantStrings(t, "relations after the syntax scope stops", s.edges(), "p.A->p.B")
	s.runMode("tc", tc, []domainmap.CodeEntity{a, b}, nil)
	wantStrings(t, "relations after both stop", s.edges())
}

// saveLegacyEdge writes an edge with no scope, as the store did before the scope_keys column.
func saveLegacyEdge(t *testing.T, s *syncStore, from, to string) {
	t.Helper()
	if err := postgres.NewPgRelationRepo(s.pool).Save(context.Background(), s.call(from, to)); err != nil {
		t.Fatalf("save legacy edge: %v", err)
	}
}

func TestUoWOwnership_LegacyEdge(t *testing.T) {
	t.Run("a syntax run keeps it when a type-check scope exists", func(t *testing.T) {
		s := newSyncStore(t, "ws-own-legacy-keep")
		a, b := s.fn("p.A", "/r/f1.go"), s.fn("p.B", "/r/f2.go")
		s.runMode("tc", tc, []domainmap.CodeEntity{a, b}, nil)
		saveLegacyEdge(t, s, "p.A", "p.B")
		s.runMode("syn", syn, []domainmap.CodeEntity{a, b}, nil)
		wantStrings(t, "relations", s.edges(), "p.A->p.B")
	})
	t.Run("a type-check run deletes it", func(t *testing.T) {
		s := newSyncStore(t, "ws-own-legacy-tc")
		a, b := s.fn("p.A", "/r/f1.go"), s.fn("p.B", "/r/f2.go")
		s.runMode("tc", tc, []domainmap.CodeEntity{a, b}, nil)
		saveLegacyEdge(t, s, "p.A", "p.B")
		s.runMode("tc", tc, []domainmap.CodeEntity{a, b}, nil)
		wantStrings(t, "relations", s.edges())
	})
	t.Run("a syntax run deletes it when no type-check scope exists", func(t *testing.T) {
		s := newSyncStore(t, "ws-own-legacy-syn")
		a, b := s.fn("p.A", "/r/f1.go"), s.fn("p.B", "/r/f2.go")
		s.runMode("syn", syn, []domainmap.CodeEntity{a, b}, nil)
		saveLegacyEdge(t, s, "p.A", "p.B")
		s.runMode("syn", syn, []domainmap.CodeEntity{a, b}, nil)
		wantStrings(t, "relations", s.edges())
	})
	t.Run("a run that produces it adopts it", func(t *testing.T) {
		s := newSyncStore(t, "ws-own-legacy-adopt")
		a, b := s.fn("p.A", "/r/f1.go"), s.fn("p.B", "/r/f2.go")
		s.runMode("tc", tc, []domainmap.CodeEntity{a, b}, nil)
		saveLegacyEdge(t, s, "p.A", "p.B")
		s.runMode("syn", syn, []domainmap.CodeEntity{a, b}, []domainmap.Relation{s.call("p.A", "p.B")})
		s.runMode("syn", syn, []domainmap.CodeEntity{a, b}, nil)
		wantStrings(t, "relations", s.edges())
	})
}
