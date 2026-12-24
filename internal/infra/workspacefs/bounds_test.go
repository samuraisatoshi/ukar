package workspacefs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/ref"
)

func TestFileRef_BoundedRead(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("l1\nl2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "big.go"), make([]byte, 9<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	reg := newReg(root)
	scope := ref.Scope{WorkspaceID: "ws"}
	c, err := reg.Resolve(context.Background(), scope, ref.Format("file", "a.go#L1-999999999"), 0, 0)
	if err != nil || c.Text != "l1\nl2\n" || c.TotalLines != 2 {
		t.Fatalf("huge range on a small file: %q %d %v", c.Text, c.TotalLines, err)
	}
	for path, want := range map[string]error{
		"big.go":       ref.ErrBadRef,
		"dir":          ref.ErrBadRef,
		"a.go\x00.txt": ref.ErrForbidden,
	} {
		_, err := reg.Resolve(context.Background(), scope, ref.Format("file", path), 0, 0)
		if !errors.Is(err, want) {
			t.Errorf("%q: want %v, got %v", path, want, err)
		}
	}
	_, err = reg.Resolve(context.Background(), scope, ref.Format("file", "big.go"), 0, 0)
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("9 MiB error must say why: %v", err)
	}
}
