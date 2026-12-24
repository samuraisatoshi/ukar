//go:build integration

package postgres_test

import (
	"context"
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

// Synthetic fixture for CD-DOMAINMAP-SECURITY-ROLES.
const roleFixtureWithDB = `package api

import (
	"context"
	"database/sql"
	"net/http"
)

type Store struct{ db *sql.DB }

func (s *Store) Find(ctx context.Context) error {
	_, err := s.db.QueryContext(ctx, "SELECT 1")
	return err
}

func GetItem(w http.ResponseWriter, r *http.Request) {}
`

// roleFixtureNoDB is the same file after an edit that removes the db call.
const roleFixtureNoDB = `package api

import (
	"context"
	"database/sql"
	"net/http"
)

type Store struct{ db *sql.DB }

func (s *Store) Find(ctx context.Context) error {
	return nil
}

func GetItem(w http.ResponseWriter, r *http.Request) {}
`

func roleRows(t *testing.T, pool *pgxpool.Pool, ws string) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT fqn || '|' || role || '|' || rule_id FROM dm_entity_roles WHERE workspace_id = $1`, ws)
	if err != nil {
		t.Fatalf("roles of %s: %v", ws, err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatalf("scan role: %v", err)
		}
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func hasRule(rows []string, ruleID string) bool {
	for _, r := range rows {
		if len(r) > len(ruleID) && r[len(r)-len(ruleID):] == ruleID {
			return true
		}
	}
	return false
}

func TestDomainMapRolesFollowTheCode(t *testing.T) {
	pool, _, _ := dmBoot(t)
	ctx := context.Background()
	rules, err := dmapp.DefaultSecRoleRules()
	if err != nil {
		t.Fatalf("rules: %v", err)
	}
	uow := postgres.NewPgUnitOfWork(pool)
	withRoles := dmapp.NewAnalyzeService(extractor.NewGoExtractor(), uow, dmapp.Config{
		RoleTagger: extractor.NewFileSecRoleTagger(rules),
		RoleStore:  postgres.NewPgEntityRoleStore(pool),
	})
	plain := dmapp.NewAnalyzeService(extractor.NewGoExtractor(), uow, dmapp.Config{})

	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("go.mod", "module example.com/api\n\ngo 1.22\n")
	analyze := func(svc *dmapp.AnalyzeService, ws string) {
		t.Helper()
		opts := domainmap.ExtractOptions{Root: root, Language: "go", WorkspaceID: ws, Mode: domainmap.ExtractModeTypeCheck}
		if _, err := svc.Analyze(ctx, opts); err != nil {
			t.Fatalf("analyze ws=%s: %v", ws, err)
		}
	}

	const inc = "ws-roles-incremental"
	steps := []struct {
		name   string
		apply  func()
		wantDB bool
		none   bool
	}{
		{"handler and db call", func() { write("api.go", roleFixtureWithDB) }, true, false},
		{"mutation: the db call is removed", func() { write("api.go", roleFixtureNoDB) }, false, false},
		{"the file is deleted", func() {
			if err := os.Remove(filepath.Join(root, "api.go")); err != nil {
				t.Fatalf("remove: %v", err)
			}
		}, false, true},
	}
	for i, s := range steps {
		s.apply()
		analyze(withRoles, inc)
		fresh, bare := "ws-roles-fresh-"+s.name, "ws-roles-plain-"+s.name
		analyze(withRoles, fresh)
		analyze(plain, bare)

		got := roleRows(t, pool, inc)
		if want := roleRows(t, pool, fresh); !reflect.DeepEqual(got, want) {
			t.Fatalf("step %d (%s): incremental roles %v, fresh roles %v", i, s.name, got, want)
		}
		if hasRule(got, "go-database-sql/db_access") != s.wantDB {
			t.Fatalf("step %d (%s): db_access present = %v, want %v: %v", i, s.name, !s.wantDB, s.wantDB, got)
		}
		if s.none != (len(got) == 0) {
			t.Fatalf("step %d (%s): roles %v", i, s.name, got)
		}
		if !s.none && !hasRule(got, "go-net-http/http_handler") {
			t.Fatalf("step %d (%s): the handler role is missing: %v", i, s.name, got)
		}
		gotE, gotR := diffRows(t, pool, inc)
		wantE, wantR := diffRows(t, pool, bare)
		if !reflect.DeepEqual(gotE, wantE) || !reflect.DeepEqual(gotR, wantR) {
			t.Fatalf("step %d (%s): the role step changed the extraction rows", i, s.name)
		}
	}

	var unplaced, noSpan int
	if err := pool.QueryRow(ctx, `SELECT unplaced_matches, no_span_entities FROM dm_scope_role_coverage WHERE workspace_id = $1`, inc).Scan(&unplaced, &noSpan); err != nil {
		t.Fatalf("coverage row of %s: %v", inc, err)
	}
	facts, err := dmapp.NewCallCoverageService(postgres.NewPgExtractStateRepo(pool), postgres.NewPgEntityRoleStore(pool)).CallCoverage(ctx, inc)
	if err != nil || len(facts) != 1 {
		t.Fatalf("call coverage of %s: facts=%v err=%v", inc, facts, err)
	}
	if f := facts[0]; f.Language != "go" || f.Mode != domainmap.ExtractModeTypeCheck || !f.Measured || len(f.Gaps) != 0 || f.Roles == nil {
		t.Fatalf("call coverage fact: %+v", f)
	}
}

// TestDomainMapRolesCascadeOnEntityDelete proves the FK: an entity delete removes its roles.
func TestDomainMapRolesCascadeOnEntityDelete(t *testing.T) {
	pool, _, _ := dmBoot(t)
	ctx := context.Background()
	const ws = "ws-roles-cascade"
	if _, err := pool.Exec(ctx, `INSERT INTO dm_entities (workspace_id, fqn, kind, name, package, file, line) VALUES ($1, 'p.H', 'func', 'H', 'p', 'h.go', 1)`, ws); err != nil {
		t.Fatalf("seed entity: %v", err)
	}
	store := postgres.NewPgEntityRoleStore(pool)
	res := domainmap.SecRoleScopeResult{Roles: []domainmap.EntityRole{{FQN: "p.H", Role: domainmap.SecRoleHTTPHandler, RuleID: "go-net-http/http_handler", Line: 1}}}
	if _, err := pool.Exec(ctx, `INSERT INTO dm_scope_state (workspace_id, scope_key, last_mode, updated_at) VALUES ($1, 'k', 'syntax', now())`, ws); err != nil {
		t.Fatalf("seed scope: %v", err)
	}
	if err := store.ReplaceScopeRoles(ctx, ws, "k", []string{"p.H"}, res); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if got := roleRows(t, pool, ws); len(got) != 1 {
		t.Fatalf("want 1 role, got %v", got)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM dm_entities WHERE workspace_id = $1`, ws); err != nil {
		t.Fatalf("delete entity: %v", err)
	}
	if got := roleRows(t, pool, ws); len(got) != 0 {
		t.Fatalf("an entity delete must remove its roles, got %v", got)
	}
	if err := store.ReplaceScopeRoles(ctx, ws, "k", []string{"p.H"}, res); err == nil {
		t.Fatalf("a role of an entity that does not exist must be refused")
	}
}
