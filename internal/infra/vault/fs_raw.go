
package vault

import (
	"fmt"
	"os"

	"github.com/samuraisatoshi/ukar/internal/domain/vault"
)

// ReadRaw returns a document's exact on-disk text (frontmatter + body,
// verbatim) — no frontmatter/section parsing applied. Callers that need line
// numbers matching the real file (e.g. vault_compress's S1 analysis) must use
// this instead of ReadSection/ListSections, whose VaultSection.Content strips
// the heading marker and is not addressable by absolute file line.
func (r *FilesystemVaultRepository) ReadRaw(cmd vault.ReadRawCmd) (string, error) {
	abs, err := r.absPath(cmd.Path)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return "", fmt.Errorf("vault: read %s: %w", cmd.Path, err)
	}
	return string(data), nil
}

// WriteRaw overwrites a document's entire on-disk text. Unlike WriteSection,
// it performs no heading lookup or merge — the caller (e.g. vault_compress's
// apply stage) is expected to have already computed the full resulting text.
func (r *FilesystemVaultRepository) WriteRaw(cmd vault.WriteRawCmd) error {
	abs, err := r.absPath(cmd.Path)
	if err != nil {
		return err
	}
	if err := os.WriteFile(abs, []byte(cmd.Content), 0o644); err != nil {
		return fmt.Errorf("vault: write %s: %w", cmd.Path, err)
	}
	return nil
}

