package vault

import (
	"fmt"
	"os"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/vault"
)

// ListSections returns all headings (level + text) from a vault document.
// Reuses parseSections from fs_repository.go (same package).
func (r *FilesystemVaultRepository) ListSections(cmd vault.ListSectionsCmd) ([]vault.VaultSection, error) {
	abs, err := r.absPath(cmd.Path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("vault: read %s: %w", cmd.Path, err)
	}
	pd := parseDocument(string(data))
	lines := strings.Split(pd.body, "\n")
	secs := parseSections(lines)
	out := make([]vault.VaultSection, 0, len(secs))
	for _, s := range secs {
		out = append(out, vault.VaultSection{Heading: s.heading, Level: s.level})
	}
	return out, nil
}
