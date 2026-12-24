//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/tip"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// backslashText is a real-world string that used to break the content_hash
// generated column: text::bytea parses it as bytea "escape format", and a
// single backslash not forming a valid \\ or \NNN escape is a parse error
// (SQLSTATE 22P02) — exactly what Walaa hit in production trying to add a KB
// entry mentioning this very script path.
const backslashText = `rode scripts\start-ukar.bat no Windows`

// CD-KB-TIPS-BYTEA-CAST-BACKSLASH: workspace_kb.Add and workspace_tips.Add
// must accept problem/solution/content containing a raw backslash, and the
// generated content_hash must not change for text that never had a backslash
// in the first place (no dedup regression for existing content).

func TestPgKBRepo_Add_AcceptsBackslashInProblemAndSolution(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgKBRepo(pool, kbWorkspace)

	e, err := kb.NewKBEntry(kbWorkspace, "problema com "+backslashText, nil,
		"solução: "+backslashText, "", "", nil)
	if err != nil {
		t.Fatalf("NewKBEntry: %v", err)
	}

	if _, err := repo.Add(ctx, e); err != nil {
		t.Fatalf("Add with backslash in problem/solution: %v (this is the exact production error Walaa hit)", err)
	}
}

func TestPgKBRepo_Add_HashUnchangedForTextWithoutBackslash(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgKBRepo(pool, kbWorkspace)

	e, err := kb.NewKBEntry(kbWorkspace, "problema sem barra invertida", nil,
		"solução sem barra invertida", "", "", nil)
	if err != nil {
		t.Fatalf("NewKBEntry: %v", err)
	}

	stored, err := repo.Add(ctx, e)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}

	// The fixed expression (replace+::bytea) must be byte-identical to the
	// original bare ::bytea cast for text with no backslash — verified
	// directly against the generated column via a raw query, since KBEntry
	// doesn't carry content_hash itself.
	var dbHash, wantHash string
	if err := pool.QueryRow(ctx, `SELECT content_hash FROM workspace_kb WHERE id=$1`, stored.ID).Scan(&dbHash); err != nil {
		t.Fatalf("query content_hash: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT encode(sha256((($1::text) || ($2::text))::bytea), 'hex')`,
		e.Problem, e.Solution).Scan(&wantHash); err != nil {
		t.Fatalf("compute reference hash: %v", err)
	}
	if dbHash != wantHash {
		t.Errorf("content_hash = %q, want %q (must match the original bare ::bytea cast when there's no backslash)", dbHash, wantHash)
	}
}

func TestPgTipRepo_Add_AcceptsBackslashInContent(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgTipRepo(pool, kbWorkspace)

	tp, err := tip.NewTip(kbWorkspace, backslashText, tip.CategoryFunctional)
	if err != nil {
		t.Fatalf("NewTip: %v", err)
	}

	if _, err := repo.Add(ctx, tp); err != nil {
		t.Fatalf("Add with backslash in content: %v", err)
	}
}
