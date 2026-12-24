package fsconfine

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isEnv(p string) bool { return strings.HasSuffix(p, ".env") }

// readFixture builds a root with normal, big, sensitive and linked entries.
func readFixture(t *testing.T) (root, outside string) {
	t.Helper()
	root, outside = t.TempDir(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(root, "a.txt"), []byte("l1\nl2\nl3\n"), 0o644))
	must(os.WriteFile(filepath.Join(root, ".env"), []byte("SECRET=1\n"), 0o644))
	must(os.WriteFile(filepath.Join(root, "big.txt"), make([]byte, 9<<20), 0o644))
	must(os.WriteFile(filepath.Join(outside, "s.txt"), []byte("outside\n"), 0o644))
	must(os.Mkdir(filepath.Join(root, "dir"), 0o755))
	must(os.Symlink(filepath.Join(root, "a.txt"), filepath.Join(root, "in_abs.txt")))
	must(os.Symlink("a.txt", filepath.Join(root, "in_rel.txt")))
	must(os.Symlink(filepath.Join(outside, "s.txt"), filepath.Join(root, "out.txt")))
	must(os.Symlink("../"+filepath.Base(outside)+"/s.txt", filepath.Join(root, "out_rel.txt")))
	must(os.Symlink(filepath.Join(root, ".env"), filepath.Join(root, "env.txt")))
	return root, outside
}

func TestOpenRegular_ConfinesAndBounds(t *testing.T) {
	root, outside := readFixture(t)
	cases := []struct {
		name, path string
		want       error
	}{
		{"normal", "a.txt", nil},
		{"absolute normal", filepath.Join(root, "a.txt"), nil},
		{"link inside to inside (absolute)", "in_abs.txt", nil},
		{"link inside to inside (relative)", "in_rel.txt", nil},
		{"link inside to outside", "out.txt", ErrOutsideRoots},
		{"relative link to outside", "out_rel.txt", ErrOutsideRoots},
		{"link to .env inside", "env.txt", ErrSensitive},
		{"sensitive", ".env", ErrSensitive},
		{"dot-dot", "../" + filepath.Base(outside) + "/s.txt", ErrOutsideRoots},
		{"absolute outside", filepath.Join(outside, "s.txt"), ErrOutsideRoots},
		{"NUL byte", "a.txt\x00.go", ErrOutsideRoots},
		{"9 MiB", "big.txt", ErrTooLarge},
		{"directory", "dir", ErrNotRegular},
		{"missing", "none.txt", fs.ErrNotExist},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := OpenRegular([]string{root}, tc.path, MaxReadBytes, isEnv)
			if tc.want != nil {
				if !errors.Is(err, tc.want) || f != nil {
					t.Fatalf("want %v, got %v", tc.want, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("want a file, got %v", err)
			}
			defer f.Close()
			if b, _ := io.ReadAll(f); string(b) != "l1\nl2\nl3\n" {
				t.Fatalf("read %q", b)
			}
		})
	}
}

func TestReadLineRange_StopsAtTheRange(t *testing.T) {
	lines, eof, err := ReadLineRange(strings.NewReader("l1\nl2\nl3"), 1, 999999999)
	if err != nil || !eof || strings.Join(lines, "") != "l1\nl2\nl3" {
		t.Fatalf("huge range on a small file: %q %v %v", lines, eof, err)
	}
	lines, eof, err = ReadLineRange(strings.NewReader("l1\nl2\nl3\n"), 2, 2)
	if err != nil || eof || len(lines) != 1 || lines[0] != "l2\n" {
		t.Fatalf("single line: %q %v %v", lines, eof, err)
	}
	lines, eof, _ = ReadLineRange(strings.NewReader("l1\n"), 5, 9)
	if len(lines) != 0 || !eof {
		t.Fatalf("range after the end: %q %v", lines, eof)
	}
}
