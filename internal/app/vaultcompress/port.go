
// Package vaultcompress orchestrates vault_compress's async job: S1
// (vaultops, deterministic) + S2 (LLM narrative judge) analysis in the
// background, a recoverable job_id/status surface, and a separate,
// confirm-gated apply stage that backs up each document via git before
// overwriting it. HTTP wiring lives in internal/infra/httpapi/vault.
package vaultcompress

import (
	"context"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/vault"
)

// DocReader is the minimal vault port used to discover and read the
// documents a compression job analyzes or re-reads before applying. Satisfied
// structurally by internal/app/vault.VaultService (ListDocuments + ReadRaw) —
// same ISP convention as vaultops.CardReader, no wrapper needed.
type DocReader interface {
	ListDocuments(cmd vault.ListDocumentsCmd) ([]vault.VaultDocument, error)
	ReadRaw(cmd vault.ReadRawCmd) (string, error)
}

// DocWriter is the minimal vault port used by the apply stage to persist a
// compressed document.
type DocWriter interface {
	WriteRaw(cmd vault.WriteRawCmd) error
}

// BackupCommitter commits a document's CURRENT on-disk content to git before
// the apply stage overwrites it (AC4). Implemented by internal/infra/vaultgit.
type BackupCommitter interface {
	CommitBackup(ctx context.Context, docRelPath, message string) error
}

// Clock supplies wall-clock time to the job manager; the app layer never
// reads time.Now directly (same convention as kanban.Clock, domainmap.Clock).
type Clock interface {
	Now() time.Time
}

