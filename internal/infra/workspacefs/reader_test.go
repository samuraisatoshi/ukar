package workspacefs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/ref"
)

type fixedRoots []string

func (f fixedRoots) RootsForWorkspace(context.Context, string) ([]string, error) { return f, nil }

func newReg(roots ...string) *ref.Registry {
	reg := ref.NewRegistry()
	reg.Register(ref.NewFileResolver(NewReader(fixedRoots(roots))))
	return reg
}

func readAll(t *testing.T, reg *ref.Registry, reference string) (string, int) {
	t.Helper()
	var sb strings.Builder
	p, pages := ref.Page{}, 0
	for {
		c, err := reg.ResolvePage(context.Background(), ref.Scope{WorkspaceID: "ws"}, reference, p)
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
		}
		pages++
		if c.LineCut {
			sb.WriteString(strings.TrimSuffix(c.Text, ref.CutMarker))
		} else {
			sb.WriteString(c.Text)
		}
		if c.NextOffset == nil {
			return sb.String(), pages
		}
		p.Offset, p.CharOffset = *c.NextOffset, 0
		if c.NextChar != nil {
			p.CharOffset = *c.NextChar
		}
	}
}

func TestFileRef_100KBPagesJoinExactly(t *testing.T) {
	root := t.TempDir()
	var src strings.Builder
	for i := 0; src.Len() < 100*1024; i++ {
		fmt.Fprintf(&src, "%05d \"ação\" %s\n", i, strings.Repeat("x", i%90))
		if i == 400 {
			src.WriteString(strings.Repeat("€", 30000) + "\n")
		}
	}
	src.WriteString("no trailing newline")
	if err := os.WriteFile(filepath.Join(root, "big.txt"), []byte(src.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	reg := newReg(root)
	got, pages := readAll(t, reg, ref.Format("file", "big.txt"))
	if got != src.String() {
		t.Fatalf("100 KB file pages do not join: %d vs %d bytes in %d pages", len(got), src.Len(), pages)
	}
	if pages < 2 {
		t.Fatalf("a 100 KB file must need several pages, got %d", pages)
	}
	got, _ = readAll(t, reg, ref.Format("file", filepath.Join(root, "big.txt")+"#L2-3"))
	if want := strings.Join(strings.SplitAfter(src.String(), "\n")[1:3], ""); got != want {
		t.Fatalf("absolute range read wrong: %q", got)
	}
}

func TestFileRef_RefusesEscapesAndSensitiveFiles(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	for p, body := range map[string]string{
		filepath.Join(outside, "secret.go"): "outside\n",
		filepath.Join(root, ".env"):         "SECRET=1\n",
		filepath.Join(root, "key.pem"):      "pem\n",
	} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "secret.go"), filepath.Join(root, "link.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, ".env"), filepath.Join(root, "innocent.txt")); err != nil {
		t.Fatal(err)
	}
	reg := newReg(root)
	cases := map[string]error{
		filepath.Join(outside, "secret.go"):                       ref.ErrForbidden,
		"../" + filepath.Base(outside) + "/secret.go":             ref.ErrForbidden,
		filepath.Join(root, "..", filepath.Base(outside), "x.go"): ref.ErrForbidden,
		"link.go":      ref.ErrForbidden,
		".env":         ref.ErrForbidden,
		"key.pem":      ref.ErrForbidden,
		"innocent.txt": ref.ErrForbidden,
		"missing.go":   ref.ErrUnknownRef,
	}
	for path, want := range cases {
		c, err := reg.Resolve(context.Background(), ref.Scope{WorkspaceID: "ws"}, ref.Format("file", path), 0, 0)
		if !errors.Is(err, want) || c.Text != "" {
			t.Errorf("%s: want %v, got %v (text %q)", path, want, err, c.Text)
		}
	}
	if _, err := reg.Resolve(context.Background(), ref.Scope{}, ref.Format("file", "a.go"), 0, 0); !errors.Is(err, ref.ErrBadRef) || !strings.Contains(err.Error(), "X-Ukar-Workspace header is required") {
		t.Fatalf("no workspace must be refused with 400, got %v", err)
	}
}
