package portability_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	app "github.com/samuraisatoshi/ukar/internal/app/portability"
	dom "github.com/samuraisatoshi/ukar/internal/domain/portability"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	"github.com/samuraisatoshi/ukar/internal/infra/tipiti"
)

type staticWSLookup struct {
	ws dom.WorkspaceMeta
}

func (s staticWSLookup) LookupWorkspace(_ context.Context, _ string) (dom.WorkspaceMeta, error) {
	return s.ws, nil
}

func TestPortabilityRoundTripE2E(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live Tipiti + NFSv3 + Postgres E2E test in -short mode")
	}
	arch := tipiti.NewCLIAdapter()
	if _, err := arch.ResolveBinary(); err != nil {
		if os.Getenv("UKAR_E2E") == "1" {
			t.Fatalf("tipiti required for E2E: %v", err)
		}
		t.Skipf("tipiti not available: %v", err)
	}
	dsn := strings.TrimSpace(os.Getenv("UKAR_PG_DSN"))
	if dsn == "" {
		dsn = "postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Skipf("pgxpool connect failed: %v", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		if os.Getenv("UKAR_E2E") == "1" {
			t.Fatalf("postgres unreachable for E2E: %v", err)
		}
		t.Skipf("postgres unreachable: %v", err)
	}

	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	srcID := "wsp-e2e-src-" + stamp
	dstID := "wsp-e2e-dst-" + stamp
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	vaultRel := ".ukar/vault"
	noteContent := "# Portability E2E\n\nZero-extract NFSv3 round-trip note.\n"
	noteSum := sha256.Sum256([]byte(noteContent))
	notePath := filepath.Join(srcDir, vaultRel, "notes", "arch.md")
	if err := os.MkdirAll(filepath.Dir(notePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(notePath, []byte(noteContent), 0o644); err != nil {
		t.Fatal(err)
	}

	cleanupWS := func(wsID string) {
		for _, q := range []string{
			`DELETE FROM kb_criteria WHERE workspace_id=$1`,
			`DELETE FROM kb_cards WHERE workspace_id=$1`,
			`DELETE FROM kb_sprints WHERE workspace_id=$1`,
			`DELETE FROM kb_epics WHERE workspace_id=$1`,
			`DELETE FROM workspace_kb WHERE workspace_id=$1`,
			`DELETE FROM workspace_tips WHERE workspace_id=$1`,
			`DELETE FROM iac_config WHERE workspace_id=$1`,
			`DELETE FROM workspace_envs WHERE workspace_id=$1`,
			`DELETE FROM workspaces WHERE id=$1`,
		} {
			_, _ = pool.Exec(context.Background(), q, wsID)
		}
	}
	t.Cleanup(func() {
		cleanupWS(srcID)
		cleanupWS(dstID)
	})

	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	now := time.Now().UTC()
	mustExec(`INSERT INTO workspaces (id, name, directory, status, vault_rel, created_at, updated_at) VALUES ($1,$2,$3,'active',$4,$5,$5)`,
		srcID, "E2E Source", srcDir, vaultRel, now)
	mustExec(`INSERT INTO workspace_envs (workspace_id, key, value) VALUES ($1,'API_SECRET','super-secret')`, srcID)
	mustExec(`INSERT INTO iac_config (workspace_id, name, env, value, secret, updated_at) VALUES ($1,'public_flag','prod','on',false,$2)`, srcID, now)
	mustExec(`INSERT INTO iac_config (workspace_id, name, env, value, secret, updated_at) VALUES ($1,'private_key','prod','do-not-export',true,$2)`, srcID, now)
	mustExec(`INSERT INTO workspace_tips (id, workspace_id, content, category, created_at) VALUES ($1,$2,'Use Tipiti NFSv3','ops',$3)`,
		"tip-e2e-"+stamp, srcID, now)
	mustExec(`INSERT INTO workspace_kb (id, workspace_id, problem, solution, rationale, tags, status, confidence, created_at, updated_at) VALUES ($1,$2,'Low disk on import','Mount tipiti via NFSv3','Zero extraction',ARRAY['tipiti'],'published',0.9,$3,$3)`,
		"kb-e2e-"+stamp, srcID, now)
	epicID := "EP-E2E-" + stamp
	sprintID := "SP-E2E-" + stamp
	cardID := "CD-E2E-" + stamp
	mustExec(`INSERT INTO kb_epics (id, workspace_id, title, description, status, priority, created_at) VALUES ($1,$2,'E2E Epic','desc','backlog','high',$3)`,
		epicID, srcID, now)
	mustExec(`INSERT INTO kb_sprints (id, workspace_id, name, goal, status, created_at) VALUES ($1,$2,'E2E Sprint','goal','planning',$3)`,
		sprintID, srcID, now)
	mustExec(`INSERT INTO kb_cards (id, workspace_id, epic_id, sprint_id, title, description, status, priority, created_at) VALUES ($1,$2,$3,$4,'E2E Card','desc','backlog','high',$5)`,
		cardID, srcID, epicID, sprintID, now)
	mustExec(`INSERT INTO kb_criteria (card_id, workspace_id, position, description, met) VALUES ($1,$2,0,'Round trips cleanly',true)`,
		cardID, srcID)

	store := postgres.NewPgPortabilityStore(pool)
	exp := app.NewExporter(staticWSLookup{ws: dom.WorkspaceMeta{
		ID: srcID, Name: "E2E Source", Directory: srcDir, VaultRel: vaultRel,
	}}, store, arch)
	archivePath := filepath.Join(t.TempDir(), srcID+".tipiti")
	expRes, err := exp.Export(ctx, app.ExportRequest{
		WorkspaceID: srcID,
		OutputPath:  archivePath,
		Profile:     dom.ProfileBalanced,
		UkarVersion: "e2e",
	})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if expRes.TablesExported < 5 || expRes.VaultFiles != 1 || expRes.CompressedBytes == 0 || len(expRes.SHA256) != 64 {
		t.Fatalf("unexpected ExportResult: %+v", expRes)
	}
	// Remove source workspace rows to simulate importing onto a clean destination machine.
	cleanupWS(srcID)

	imp := app.NewImporter(store, arch)
	impRes, err := imp.Import(ctx, app.ImportRequest{
		ArchivePath:       archivePath,
		TargetDir:         dstDir,
		TargetWorkspaceID: dstID,
		ConflictPolicy:    dom.ConflictRename,
	})
	if err != nil {
		t.Fatalf("Import over live NFSv3: %v", err)
	}
	if !impRes.ZeroExtract || impRes.MountMode != "nfsv3-ro" || !impRes.Unmounted || impRes.WorkspaceID != dstID {
		t.Fatalf("unexpected ImportResult: %+v", impRes)
	}

	// Verify DB parity and secret exclusion.
	countOf := func(q string, id string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, id).Scan(&n); err != nil {
			t.Fatalf("count %q: %v", q, err)
		}
		return n
	}
	// Relocated directory verified immediately below.
	var relocatedDir string
	if err := pool.QueryRow(ctx, `SELECT directory FROM workspaces WHERE id=$1`, dstID).Scan(&relocatedDir); err != nil {
		t.Fatalf("query relocated workspace: %v", err)
	}
	if relocatedDir != filepath.Clean(dstDir) {
		t.Fatalf("directory = %q, want %q", relocatedDir, dstDir)
	}
	if got := countOf(`SELECT count(*) FROM workspace_envs WHERE workspace_id=$1`, dstID); got != 0 {
		t.Fatalf("expected 0 workspace_envs rows, got %d", got)
	}
	if got := countOf(`SELECT count(*) FROM iac_config WHERE workspace_id=$1`, dstID); got != 1 {
		t.Fatalf("expected 1 non-secret iac_config row, got %d", got)
	}
	if got := countOf(`SELECT count(*) FROM kb_cards WHERE workspace_id=$1`, dstID); got != 1 {
		t.Fatalf("expected 1 kb_cards row, got %d", got)
	}
	if got := countOf(`SELECT count(*) FROM workspace_kb WHERE workspace_id=$1`, dstID); got != 1 {
		t.Fatalf("expected 1 workspace_kb row, got %d", got)
	}
	if got := countOf(`SELECT count(*) FROM workspace_tips WHERE workspace_id=$1`, dstID); got != 1 {
		t.Fatalf("expected 1 workspace_tips row, got %d", got)
	}

	// Verify vault SHA-256 parity.
	importedNote, err := os.ReadFile(filepath.Join(dstDir, vaultRel, "notes", "arch.md"))
	if err != nil {
		t.Fatalf("read imported vault note: %v", err)
	}
	gotSum := sha256.Sum256(importedNote)
	if hex.EncodeToString(gotSum[:]) != hex.EncodeToString(noteSum[:]) {
		t.Fatalf("vault note sha256 mismatch: got %x want %x", gotSum, noteSum)
	}

	// Re-importing under existing dstID must fail closed with ErrWorkspaceCollision.
	if _, err := imp.Import(ctx, app.ImportRequest{
		ArchivePath:       archivePath,
		TargetDir:         t.TempDir(),
		TargetWorkspaceID: dstID,
		ConflictPolicy:    dom.ConflictRename,
	}); !errors.Is(err, dom.ErrWorkspaceCollision) {
		t.Fatalf("expected ErrWorkspaceCollision on repeat import, got %v", err)
	}

	// Confirm zero leaked Tipiti NFSv3 mounts remain.
	psOut, err := exec.Command("ps", "-eo", "command").Output()
	if err == nil && strings.Contains(string(psOut), srcID+".tipiti") {
		t.Fatalf("leaked tipiti mount process detected for %s", srcID)
	}
}
