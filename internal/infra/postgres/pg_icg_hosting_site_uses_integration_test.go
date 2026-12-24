//go:build integration

package postgres_test

// CD-DEPLOY-DERIVE-STATIC-SITE: migration 0153 lets the relation uses start from firebase_hosting_site.
// The checks run against a real database with every migration applied, through the real ICG store.

import (
	"context"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

const (
	hostingWorkspace = "ws-hosting-site-test"
	hostingUpFile    = "migrations/0153_icg_hosting_site_uses.up.sql"
	hostingDownFile  = "migrations/0153_icg_hosting_site_uses.down.sql"
)

type hostingSource struct{ items []icgapp.ServiceConsumption }

func (s hostingSource) Consumptions(context.Context, string) ([]icgapp.ServiceConsumption, error) {
	return s.items, nil
}

func usesTypes(t *testing.T, pool *pgxpool.Pool) (from, to []string) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `SELECT from_types, to_types FROM icg_relation_types WHERE id='uses'`).Scan(&from, &to); err != nil {
		t.Fatalf("read the relation uses: %v", err)
	}
	return from, to
}

func runMigrationFile(t *testing.T, pool *pgxpool.Pool, path string) {
	t.Helper()
	sql, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if _, err := pool.Exec(context.Background(), string(sql)); err != nil {
		t.Fatalf("run %s: %v", path, err)
	}
}

func count(list []string, want string) int {
	n := 0
	for _, s := range list {
		if s == want {
			n++
		}
	}
	return n
}

// hostingSiteChecks runs every check of the migration against pool.
func hostingSiteChecks(t *testing.T, pool *pgxpool.Pool) {
	ctx := context.Background()
	svc := icgapp.NewService(postgres.NewPgICGStore(pool), nil)
	newEntity := func(id, typeID, name string) icg.Entity {
		return icg.Entity{ID: id, TypeID: typeID, Env: "dev", Name: name, WorkspaceID: hostingWorkspace}
	}

	t.Run("the relation uses starts from a hosting site once, and keeps its other sources and targets", func(t *testing.T) {
		from, to := usesTypes(t, pool)
		if count(from, "firebase_hosting_site") != 1 {
			t.Errorf("from_types = %v, want firebase_hosting_site once", from)
		}
		for _, want := range []string{"service", "cloud_scheduler_job"} {
			if count(from, want) != 1 {
				t.Errorf("from_types = %v, want %s once", from, want)
			}
		}
		for _, want := range []string{"secret", "config_param", "firebase_hosting_site"} {
			if count(to, want) != 1 {
				t.Errorf("to_types = %v, want %s once", to, want)
			}
		}
	})

	t.Run("a hosting site entity saves a uses edge to a secret", func(t *testing.T) {
		site := newEntity("dev:firebase_hosting_site:edge-site", "firebase_hosting_site", "edge-site")
		secret := newEntity("dev:secret:edge-key", "secret", "edge-key")
		for _, e := range []icg.Entity{site, secret} {
			if _, err := svc.RegisterEntity(ctx, e); err != nil {
				t.Fatalf("register %s: %v", e.ID, err)
			}
		}
		edge := icg.Edge{ID: icgapp.EdgeID(site.ID, icgapp.RelationUses, secret.ID), WorkspaceID: hostingWorkspace, FromID: site.ID, ToID: secret.ID, RelationType: icgapp.RelationUses}
		if _, err := svc.LinkEdge(ctx, edge); err != nil {
			t.Fatalf("link the edge from a hosting site: %v", err)
		}
		got, err := postgres.NewPgICGStore(pool).ListEdgesFrom(ctx, hostingWorkspace, site.ID)
		if err != nil || len(got) != 1 || got[0].ToID != secret.ID || got[0].RelationType != icgapp.RelationUses {
			t.Fatalf("edges from the site = %+v (%v)", got, err)
		}
	})

	t.Run("a secret is still not a source of uses", func(t *testing.T) {
		other := newEntity("dev:secret:other-key", "secret", "other-key")
		if _, err := svc.RegisterEntity(ctx, other); err != nil {
			t.Fatalf("register: %v", err)
		}
		edge := icg.Edge{ID: "secret-to-secret", WorkspaceID: hostingWorkspace, FromID: other.ID, ToID: "dev:secret:edge-key", RelationType: icgapp.RelationUses}
		if _, err := svc.LinkEdge(ctx, edge); !errors.Is(err, icg.ErrIncompatibleRelation) {
			t.Fatalf("err = %v, want ErrIncompatibleRelation: the migration added one source type only", err)
		}
	})

	t.Run("the derivation makes the hosting site entity and its edge, and a second run changes nothing", func(t *testing.T) {
		src := hostingSource{items: []icgapp.ServiceConsumption{
			{Service: "client-portal", Workload: "static-site", SecretRefs: []string{"portal-key:3"}},
			{Service: "core-api", SecretRefs: []string{"portal-key:3"}},
		}}
		derive := icgapp.NewConsumerDerivationService(svc, src)
		first, err := derive.Derive(ctx, hostingWorkspace, "dev")
		if err != nil {
			t.Fatalf("Derive: %v", err)
		}
		if first.Entities != 3 || first.Edges != 2 {
			t.Errorf("first run = %+v, want 3 entities (site, service, secret) and 2 edges", first)
		}
		site, err := svc.GetEntity(ctx, hostingWorkspace, "dev:firebase_hosting_site:client-portal")
		if err != nil || site.TypeID != "firebase_hosting_site" {
			t.Fatalf("site entity = %+v (%v)", site, err)
		}
		api, err := svc.GetEntity(ctx, hostingWorkspace, "dev:service:core-api")
		if err != nil || api.TypeID != "service" {
			t.Fatalf("service entity = %+v (%v)", api, err)
		}
		edges, err := postgres.NewPgICGStore(pool).ListEdgesTo(ctx, hostingWorkspace, "dev:secret:portal-key")
		if err != nil || len(edges) != 2 {
			t.Fatalf("the secret has %d consumers (%v), want 2", len(edges), err)
		}
		second, err := derive.Derive(ctx, hostingWorkspace, "dev")
		if err != nil || second.Entities != 0 {
			t.Errorf("second run = %+v (%v), want no new entity", second, err)
		}
	})

	t.Run("the migration can run twice and its down removes the hosting site only", func(t *testing.T) {
		before, _ := usesTypes(t, pool)
		runMigrationFile(t, pool, hostingUpFile)
		if again, _ := usesTypes(t, pool); !reflect.DeepEqual(again, before) {
			t.Fatalf("a second run changed from_types: %v -> %v", before, again)
		}
		runMigrationFile(t, pool, hostingDownFile)
		down, to := usesTypes(t, pool)
		if slices.Contains(down, "firebase_hosting_site") || !slices.Contains(down, "service") || !slices.Contains(to, "firebase_hosting_site") {
			t.Errorf("after down: from=%v to=%v, want no hosting site as a source and the other types kept", down, to)
		}
		runMigrationFile(t, pool, hostingUpFile)
		if restored, _ := usesTypes(t, pool); count(restored, "firebase_hosting_site") != 1 {
			t.Errorf("after up again: from=%v", restored)
		}
	})
}

func TestPgHostingSiteUses(t *testing.T) {
	hostingSiteChecks(t, kbBoot(t))
}
