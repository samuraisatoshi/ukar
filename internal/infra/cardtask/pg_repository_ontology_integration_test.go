package cardtask_test

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	infracardtask "github.com/samuraisatoshi/ukar/internal/infra/cardtask"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func TestPgCardTaskRepository_OntologyRoundTrip(t *testing.T) {
	dsn := os.Getenv("UKAR_PG_DSN")
	if dsn == "" {
		t.Skip("UKAR_PG_DSN unset; skipping Postgres cardtask ontology integration test")
	}
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	ctx := context.Background()
	pool, err := postgres.NewPool(ctx, postgres.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	ws := fmt.Sprintf("onto-ct-it-%d", time.Now().UnixNano())
	repo := infracardtask.NewPgCardTaskRepository(pool, ws)

	contract, err := domain.NewTaskContract(
		"CT-IT-1", "CD-IT-1", "Verify ontology round-trip",
		domain.Unit{Type: domain.UnitClass, Name: "infra/cardtask.PgCardTaskRepository"},
		nil, nil, []string{"INV-IT-1"}, []string{"Persist ontology columns"}, nil, nil, []int{0},
	)
	if err != nil {
		t.Fatalf("NewTaskContract: %v", err)
	}
	contract = contract.WithOntologyRefs([]string{"BR-IT-1", "BR-IT-2"}, "CAP-IT-1", []string{"PROB-IT-1"})
	task, err := domain.NewCardTask("CT-IT-1", contract, time.Now().UTC().Truncate(time.Microsecond))
	if err != nil {
		t.Fatalf("NewCardTask: %v", err)
	}
	t.Cleanup(func() {
		_ = repo.Delete(context.Background(), task.ID)
	})

	if err := repo.Save(ctx, task); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := repo.Get(ctx, task.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !reflect.DeepEqual(got.Contract.ImplementsRules, []string{"BR-IT-1", "BR-IT-2"}) {
		t.Fatalf("ImplementsRules mismatch: got %v", got.Contract.ImplementsRules)
	}
	if got.Contract.TargetsCapability != "CAP-IT-1" {
		t.Fatalf("TargetsCapability mismatch: got %q", got.Contract.TargetsCapability)
	}
	if !reflect.DeepEqual(got.Contract.AddressesProblems, []string{"PROB-IT-1"}) {
		t.Fatalf("AddressesProblems mismatch: got %v", got.Contract.AddressesProblems)
	}

	listed, err := repo.ListByCard(ctx, "CD-IT-1")
	if err != nil || len(listed) != 1 {
		t.Fatalf("ListByCard got (%d, %v)", len(listed), err)
	}
	if listed[0].Contract.TargetsCapability != "CAP-IT-1" {
		t.Fatalf("ListByCard ontology mismatch: %+v", listed[0].Contract)
	}
}
