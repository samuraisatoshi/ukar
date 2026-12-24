//go:build integration

package postgres_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestCodeGraphReaderReadsRolesCallsAndFiles: the reader gives the rows of one workspace only, sorted (CD-SECSURF-ATTACK-PATHS).
func TestCodeGraphReaderReadsRolesCallsAndFiles(t *testing.T) {
	pool, _, rels := dmBoot(t)
	ctx := context.Background()
	for _, ws := range []string{"ws-a", "ws-b"} {
		for _, fqn := range []string{"p.H", "p.DB"} {
			if _, err := pool.Exec(ctx, `INSERT INTO dm_entities (workspace_id, fqn, kind, name, package, file, line) VALUES ($1, $2, 'func', $2, 'p', '/r/'||$2||'.go', 1)`, ws, fqn); err != nil {
				t.Fatalf("seed entity: %v", err)
			}
		}
		if _, err := pool.Exec(ctx, `INSERT INTO dm_scope_state (workspace_id, scope_key, last_mode, updated_at) VALUES ($1, 'k', 'full', now())`, ws); err != nil {
			t.Fatalf("seed scope: %v", err)
		}
	}
	res := domainmap.SecRoleScopeResult{Roles: []domainmap.EntityRole{
		{FQN: "p.H", Role: domainmap.SecRoleHTTPHandler, RuleID: "r1", Line: 3}, {FQN: "p.DB", Role: domainmap.SecRoleDBAccess, RuleID: "r2", Line: 7}}}
	if err := postgres.NewPgEntityRoleStore(pool).ReplaceScopeRoles(ctx, "ws-a", "k", []string{"p.H", "p.DB"}, res); err != nil {
		t.Fatalf("roles: %v", err)
	}
	for _, rel := range []domainmap.Relation{
		{From: "p.H", To: "p.DB", Kind: domainmap.RelationKindCalls, Confidence: 1, WorkspaceID: "ws-a"},
		{From: "p.H", To: "p.DB", Kind: domainmap.RelationKind("imports"), Confidence: 1, WorkspaceID: "ws-a"},
		{From: "p.DB", To: "p.H", Kind: domainmap.RelationKindCalls, Confidence: 1, WorkspaceID: "ws-b"},
	} {
		if err := rels.Save(ctx, rel); err != nil {
			t.Fatalf("relation: %v", err)
		}
	}
	r := postgres.NewPgCodeGraphReader(pool)
	roles, err := r.Roles(ctx, "ws-a")
	wantRoles := []domainmap.EntityRole{{FQN: "p.DB", Role: domainmap.SecRoleDBAccess, RuleID: "r2", Line: 7}, {FQN: "p.H", Role: domainmap.SecRoleHTTPHandler, RuleID: "r1", Line: 3}}
	if err != nil || !reflect.DeepEqual(roles, wantRoles) {
		t.Errorf("roles: %+v %v", roles, err)
	}
	calls, err := r.Calls(ctx, "ws-a")
	if err != nil || len(calls) != 1 || calls[0].From != "p.H" || calls[0].To != "p.DB" {
		t.Errorf("calls must be the call edges of the workspace only: %+v %v", calls, err)
	}
	files, err := r.EntityFiles(ctx, "ws-a", []string{"p.H", "p.none"})
	if err != nil || !reflect.DeepEqual(files, map[string]string{"p.H": "/r/p.H.go"}) {
		t.Errorf("files: %+v %v", files, err)
	}
}
