//go:build integration

package postgres_test

import (
	"context"
	"runtime"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestPgWorkspaceRepo_FindByDirectoryPrefix_CaseInsensitiveOnNonLinux
// reproduces part of CD-UKAR-WS-ID-NORMALIZATION against real Postgres: on a
// case-insensitive filesystem (macOS/Windows), a session's actual cwd casing
// can differ from the Directory value stored at registration — the DB-level
// prefix match must still find the right workspace instead of silently
// falling through to a less-specific ancestor. Linux paths are genuinely
// case-sensitive, so this is skipped there.
func TestPgWorkspaceRepo_FindByDirectoryPrefix_CaseInsensitiveOnNonLinux(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("directory casing is significant on Linux — this scenario does not apply")
	}
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgWorkspaceRepo(pool)

	w, err := workspace.NewWorkspace("ws-dir-casing", "ws-dir-casing", "/tmp/dir-casing-rt/Agent-C")
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	if err := repo.Save(ctx, w); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindByDirectoryPrefix(ctx, "/tmp/dir-casing-rt/agent-c/some/file.go")
	if err != nil {
		t.Fatalf("FindByDirectoryPrefix: %v", err)
	}
	if got == nil || got.ID.String() != "ws-dir-casing" {
		t.Fatalf("FindByDirectoryPrefix with differing cwd casing = %v, want ws-dir-casing", got)
	}
}
