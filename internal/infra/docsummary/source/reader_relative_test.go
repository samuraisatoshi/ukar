package source

import (
	"context"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// A jail that gives a relative path would make the reader open a file against the working directory.
func TestReader_Read_RelativePathFromTheJailIsRefused(t *testing.T) {
	tr := newTree(t)
	jail := func([]string, string) (string, error) { return "docs/a.md", nil }
	_, err := newJailReader(t, jail, tr.ws).Read(context.Background(), "notes.txt")
	wantErr(t, err, ds.ErrInvalid, "relative path", "notes.txt")
}
