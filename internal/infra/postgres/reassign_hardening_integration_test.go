//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// CD-747: hardening do reassign. Dois gaps fechados:
//   (1) guarda de colisao de id no target (ErrCollision -> 409, nao 23505/500);
//   (2) cascade epic->cards (reassign de epic move tambem os cards do epic).

// TestReassignCollisionGuard: o mesmo id existe em A e B (legitimo sob PK
// composto). Reassign A->B deve falhar com ErrCollision ANTES de qualquer UPDATE
// e fazer rollback (o card permanece em A).
func TestReassignCollisionGuard(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	const wsA, wsB = "ws-rsgcol-a", "ws-rsgcol-b"
	rsgRegisterWS(t, pool, ctx, wsA, wsB)

	if err := postgres.NewPgCardRepo(pool, wsA).SaveCard(ctx, cpkCard("CD-COL", wsA, "in A", kanban.PriorityHigh, "c1", "c2")); err != nil {
		t.Fatalf("save A: %v", err)
	}
	if err := postgres.NewPgCardRepo(pool, wsB).SaveCard(ctx, cpkCard("CD-COL", wsB, "in B", kanban.PriorityHigh, "c1", "c2")); err != nil {
		t.Fatalf("save B: %v", err)
	}

	rr := postgres.NewPgReassignRepo(pool)
	if _, err := rr.ReassignTree(ctx, wsA, wsB, nil, nil, []string{"CD-COL"}); !errors.Is(err, kanban.ErrCollision) {
		t.Fatalf("expected kanban.ErrCollision, got %v", err)
	}

	// Rollback: o card segue em A (nada foi movido).
	if _, err := postgres.NewPgCardRepo(pool, wsA).GetCard(ctx, "CD-COL"); err != nil {
		t.Fatalf("card should remain in source A after blocked reassign: %v", err)
	}
}

// TestReassignEpicCascadesCards: reassign de um epic (sem listar cards) deve
// arrastar os cards do epic para o target (CD-747), em vez de orfanar na source.
func TestReassignEpicCascadesCards(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	const wsA, wsB = "ws-rsgep-a", "ws-rsgep-b"
	rsgRegisterWS(t, pool, ctx, wsA, wsB)

	if err := postgres.NewPgCardRepo(pool, wsA).SaveCard(ctx, cpkCard("CD-CAS", wsA, "child of epic", kanban.PriorityHigh, "c1")); err != nil {
		t.Fatalf("save card: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE kb_cards SET epic_id=$1 WHERE id=$2 AND workspace_id=$3`, "EP-CAS", "CD-CAS", wsA); err != nil {
		t.Fatalf("set epic_id: %v", err)
	}

	// Reassign APENAS o epic id — o card filho deve cascatear para B.
	rr := postgres.NewPgReassignRepo(pool)
	if _, err := rr.ReassignTree(ctx, wsA, wsB, []string{"EP-CAS"}, nil, nil); err != nil {
		t.Fatalf("reassign epic: %v", err)
	}

	if _, err := postgres.NewPgCardRepo(pool, wsB).GetCard(ctx, "CD-CAS"); err != nil {
		t.Fatalf("epic child card not cascaded to target B: %v", err)
	}
	if _, err := postgres.NewPgCardRepo(pool, wsA).GetCard(ctx, "CD-CAS"); err == nil {
		t.Fatalf("epic child card still in source A after cascade")
	}
}
