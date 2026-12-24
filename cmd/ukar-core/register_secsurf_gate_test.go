package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/adopr"
	secsurfaceinfra "github.com/samuraisatoshi/ukar/internal/infra/secsurface"
)

// The shipped gate config loads and covers no repository, so no PR changes behavior until the owner turns it on.
func TestShippedGateConfigCoversNothing(t *testing.T) {
	t.Chdir("../..")
	g, err := newSecSurfPRGate(coreDeps{}, secsurfaceinfra.DefaultGateConfig)
	if err != nil {
		t.Fatalf("the shipped config must load: %v", err)
	}
	if g.CoversRepo("IA", "ukar") || g.Covers("IA", "ukar", "dev") {
		t.Error("the shipped config must cover no repository")
	}
}

// A config that does not load gives a gate that refuses every PR with the cause, never an open gate.
func TestBrokenGateConfigRefusesEveryPR(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "gate.yaml")
	if err := os.WriteFile(bad, []byte("version: 1\nrepos: []\nopen: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := newSecSurfPRGate(coreDeps{logger: slog.New(slog.DiscardHandler)}, filepath.Join(t.TempDir(), "none.yaml")); err != nil {
		t.Fatalf("a missing config means no gate, not a refusal: %v", err)
	}
	if _, err := newSecSurfPRGate(coreDeps{}, bad); err == nil {
		t.Fatal("an unknown key must fail the load")
	}
	g := brokenGate{err: errors.New("read config/secsurf-gate.yaml: no such file")}
	err := g.Check(context.Background(), adopr.GateRequest{})
	if !g.Covers("any", "any", "any") || !errors.Is(err, adopr.ErrSecurityGate) || !strings.Contains(err.Error(), "no such file") {
		t.Errorf("a broken gate covers all and names the cause: %v", err)
	}
}

// A check service that does not load refuses the listed repositories only. Other repositories keep no gate.
func TestFailedCheckServiceRefusesListedReposOnly(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "gate.yaml")
	body := "version: 1\nrepos:\n  - {workspace: W, project: P, repositories: [x], branches: [dev]}\n"
	if err := os.WriteFile(cfg, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	// The test runs in cmd/ukar-core, where config/security-surface does not exist, so the packs do not load.
	g, err := newSecSurfPRGate(coreDeps{logger: slog.New(slog.DiscardHandler)}, cfg)
	if err != nil {
		t.Fatalf("a valid config must give a gate: %v", err)
	}
	if g.Covers("P", "y", "dev") || g.CoversRepo("P", "y") || !g.Covers("P", "x", "dev") {
		t.Error("only the listed repository is gated")
	}
	err = g.Check(context.Background(), adopr.GateRequest{ProjectID: "P", RepositoryID: "x", TargetBranch: "dev", SourceCommit: "s", TargetCommit: "t"})
	if !errors.Is(err, adopr.ErrSecurityGate) || !strings.Contains(err.Error(), "the check service did not load") {
		t.Errorf("the listed repository is refused with the cause: %v", err)
	}
}
