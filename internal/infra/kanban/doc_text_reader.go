package kbinfra

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/samuraisatoshi/ukar/internal/domain/vault"
)

// rawDocReader is the part of the vault repository that the doc reader needs.
type rawDocReader interface {
	ReadRaw(cmd vault.ReadRawCmd) (string, error)
}

// VaultDocTextReader implements kbapp.DocTextReader over the vault repository.
type VaultDocTextReader struct {
	repo rawDocReader
}

// NewVaultDocTextReader returns a reader of the docs of the vault of repo.
func NewVaultDocTextReader(repo rawDocReader) *VaultDocTextReader {
	return &VaultDocTextReader{repo: repo}
}

// ReadDocText reads the doc at ref. A missing doc is found false with no error. A ref that leaves the vault,
// and any other read failure, is an error with the ref in its message.
func (r *VaultDocTextReader) ReadDocText(_ context.Context, ref string) (string, bool, error) {
	text, err := r.repo.ReadRaw(vault.ReadRawCmd{Path: ref})
	switch {
	case err == nil:
		return text, true, nil
	case errors.Is(err, fs.ErrNotExist):
		return "", false, nil
	default:
		return "", false, fmt.Errorf("read the doc %q: %w", ref, err)
	}
}
