package runbookapp_test

import (
	"context"
	"strings"
	"testing"

	runbookapp "github.com/samuraisatoshi/ukar/internal/app/runbook"
	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

func mkRunbook(id, title string, typ runbook.RunbookType, chain []runbook.ChainLink, cmd string) runbook.Runbook {
	return runbook.Runbook{
		ID:          id,
		WorkspaceID: "ws1",
		Title:       title,
		Type:        typ,
		Chain:       chain,
		Steps:       []runbook.Step{{Command: cmd, Target: runbook.TargetLocal}},
	}
}

func TestExport_RedactsSecretsWhenAsked(t *testing.T) {
	ctx := context.Background()
	fs := newFakeStore()
	svc := runbookapp.NewService(fs, fs)
	r := mkRunbook("deploy", "Deploy", "", nil, "curl -H 'token: abcdef123456xyz' https://api")
	if _, err := svc.Register(ctx, r); err != nil {
		t.Fatalf("register: %v", err)
	}

	redacted, err := svc.Export(ctx, "ws1", nil, "", true)
	if err != nil {
		t.Fatalf("export redacted: %v", err)
	}
	if len(redacted.Runbooks) != 1 {
		t.Fatalf("expected 1 runbook, got %d", len(redacted.Runbooks))
	}
	if strings.Contains(redacted.Runbooks[0].Steps[0].Command, "abcdef123456xyz") {
		t.Errorf("secret must be masked in redacted export, got %q", redacted.Runbooks[0].Steps[0].Command)
	}
	if redacted.Version != "1" {
		t.Errorf("expected bundle version 1, got %q", redacted.Version)
	}

	verbatim, err := svc.Export(ctx, "ws1", nil, "", false)
	if err != nil {
		t.Fatalf("export verbatim: %v", err)
	}
	if !strings.Contains(verbatim.Runbooks[0].Steps[0].Command, "abcdef123456xyz") {
		t.Errorf("redact=false must keep the command verbatim, got %q", verbatim.Runbooks[0].Steps[0].Command)
	}
}

func TestExport_FilterByType(t *testing.T) {
	ctx := context.Background()
	fs := newFakeStore()
	svc := runbookapp.NewService(fs, fs)
	_, _ = svc.Register(ctx, mkRunbook("r1", "R1", runbook.TypeOneShot, nil, "echo 1"))
	_, _ = svc.Register(ctx, mkRunbook("r2", "R2", runbook.TypeWorkspaceReusable, nil, "echo 2"))

	b, err := svc.Export(ctx, "ws1", nil, runbook.TypeOneShot, true)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if len(b.Runbooks) != 1 || b.Runbooks[0].ID != "r1" {
		t.Errorf("type filter should return only r1, got %v", b.Runbooks)
	}
}

func TestImport_TwoPhaseChainOrderIndependent(t *testing.T) {
	ctx := context.Background()
	fs := newFakeStore()
	svc := runbookapp.NewService(fs, fs)
	// "a" chains to "b" but is listed FIRST — a naive in-order import would fail
	// validateChainRefs because "b" does not exist yet.
	bundle := runbookapp.ExportBundle{Version: "1", Runbooks: []runbook.Runbook{
		mkRunbook("a", "A", "", []runbook.ChainLink{{RunbookID: "b", When: runbook.OnSuccess}}, "echo a"),
		mkRunbook("b", "B", "", nil, "echo b"),
	}}
	res, err := svc.Import(ctx, "ws2", bundle)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if len(res.Imported) != 2 {
		t.Errorf("expected 2 imported, got %v (warnings: %v)", res.Imported, res.Warnings)
	}
	if len(res.ChainApplied) != 1 || res.ChainApplied[0] != "a" {
		t.Errorf("expected chain applied for a, got %v", res.ChainApplied)
	}
	if len(res.Dangling) != 0 {
		t.Errorf("expected no dangling, got %v", res.Dangling)
	}
	got, err := svc.Show(ctx, "ws2", "a")
	if err != nil {
		t.Fatalf("show a: %v", err)
	}
	if len(got.Chain) != 1 || got.Chain[0].RunbookID != "b" {
		t.Errorf("imported a should keep chain→b, got %v", got.Chain)
	}
	if got.WorkspaceID != "ws2" {
		t.Errorf("import must rebind workspace to ws2, got %q", got.WorkspaceID)
	}
}

func TestImport_DanglingChainReported(t *testing.T) {
	ctx := context.Background()
	fs := newFakeStore()
	svc := runbookapp.NewService(fs, fs)
	bundle := runbookapp.ExportBundle{Version: "1", Runbooks: []runbook.Runbook{
		mkRunbook("a", "A", "", []runbook.ChainLink{{RunbookID: "ghost", When: runbook.Always}}, "echo a"),
	}}
	res, err := svc.Import(ctx, "ws2", bundle)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if len(res.Imported) != 1 {
		t.Errorf("a must still be imported (chainless), got %v", res.Imported)
	}
	if len(res.Dangling) != 1 || res.Dangling[0] != "a" {
		t.Errorf("expected a reported dangling, got %v", res.Dangling)
	}
	got, _ := svc.Show(ctx, "ws2", "a")
	if len(got.Chain) != 0 {
		t.Errorf("dangling chain must not persist, got %v", got.Chain)
	}
}
