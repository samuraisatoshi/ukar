package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/samuraisatoshi/ukar/internal/app/vaultcompress"
	"github.com/samuraisatoshi/ukar/internal/infra/vaultgit"
)

// unavailableGitBackup is used in place of *vaultgit.GitBackupCommitter when
// the real committer couldn't initialise — most commonly because
// VAULT_BASE_PATH is not inside a git working tree, which is the normal state
// of a freshly packaged install (CD-VAULT-GITBACKUP-FATAL-FRESH-INSTALL): the
// distributed package never ships a git-initialised vault, so treating this
// as fatal at boot made every real installation of ukar-core unable to start.
//
// Git-backup only matters to vault_compress/vault_dedup's apply stage (backup
// a document before overwriting it); every other feature — vault read/write,
// domainmap, kanban, etc. — has no dependency on it. Booting without it and
// failing just those two apply paths, loudly and by name, is strictly better
// than refusing to boot at all.
type unavailableGitBackup struct{ reason error }

func (u unavailableGitBackup) CommitBackup(_ context.Context, _, _ string) error {
	return fmt.Errorf("vault git-backup unavailable: %w", u.reason)
}

// resolveVaultGitBackup tries to initialise the real git backup committer for
// vaultBasePath and falls back to unavailableGitBackup when that fails,
// logging a warning instead of taking down the whole server (CD-VAULT-
// GITBACKUP-FATAL-FRESH-INSTALL).
func resolveVaultGitBackup(ctx context.Context, vaultBasePath string, logger *slog.Logger) vaultcompress.BackupCommitter {
	committer, err := vaultgit.NewGitBackupCommitter(ctx, vaultBasePath)
	if err != nil {
		logger.Warn("vault_compress: git backup committer unavailable — apply stage will fail by name until VAULT_BASE_PATH is a git working tree", "err", err)
		return unavailableGitBackup{reason: err}
	}
	return committer
}
