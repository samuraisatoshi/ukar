package source

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
	"github.com/samuraisatoshi/ukar/internal/domain/pathsafe"
	"github.com/samuraisatoshi/ukar/internal/infra/fsconfine"
)

type fakeRoots struct {
	roots []string
	err   error
}

func (f fakeRoots) Roots(context.Context) ([]string, error) { return f.roots, f.err }

// tree is a temp tree: ws is the workspace root, ext an external root, outside is not a root.
type tree struct{ base, ws, outside, ext string }

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(p), err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}

func newTree(t *testing.T) tree {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolve the temp dir: %v", err)
	}
	tr := tree{base: base, ws: filepath.Join(base, "ws"), outside: filepath.Join(base, "outside"), ext: filepath.Join(base, "ext")}
	writeFile(t, filepath.Join(tr.ws, "docs", "a.md"), "# A\n\nbody\n")
	writeFile(t, filepath.Join(tr.ws, "main.go"), "package main\n")
	writeFile(t, filepath.Join(tr.ws, "notes.txt"), "plain notes\n")
	writeFile(t, filepath.Join(base, "outside.md"), "outside text\n")
	writeFile(t, filepath.Join(tr.outside, "secret.md"), "secret\n")
	writeFile(t, filepath.Join(tr.ext, "e.md"), "# External\n")
	return tr
}

// newReader builds a Reader on the real audited jail, fsconfine.Resolve.
func newReader(t *testing.T, roots ...string) *Reader {
	t.Helper()
	return newJailReader(t, fsconfine.Resolve, roots...)
}

func newJailReader(t *testing.T, jail ConfineFunc, roots ...string) *Reader {
	t.Helper()
	r, err := NewReader(fakeRoots{roots: roots}, jail)
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	return r
}

func link(t *testing.T, target, name string) {
	t.Helper()
	if err := os.Symlink(target, name); err != nil {
		t.Skipf("symlink is not available: %v", err)
	}
}

func readOK(t *testing.T, r *Reader, target string) ds.Source {
	t.Helper()
	src, err := r.Read(context.Background(), target)
	if err != nil {
		t.Fatalf("Read(%q): %v", target, err)
	}
	return src
}

// wantErr checks that err wraps sentinel (when not nil) and holds every part in its text.
func wantErr(t *testing.T, err, sentinel error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("want an error, got nil")
	}
	if sentinel != nil && !errors.Is(err, sentinel) {
		t.Errorf("error %q does not wrap %v", err, sentinel)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error %q does not contain %q", err, part)
		}
	}
}

func TestNewReader_NilProviderIsInvalid(t *testing.T) {
	r, err := NewReader(nil, fsconfine.Resolve)
	wantErr(t, err, ds.ErrInvalid, "provider")
	if r != nil {
		t.Error("want a nil reader with a nil provider")
	}
}

func TestNewReader_NilConfineIsInvalid(t *testing.T) {
	r, err := NewReader(fakeRoots{}, nil)
	wantErr(t, err, ds.ErrInvalid, "confine")
	if r != nil {
		t.Error("want a nil reader with a nil confine function")
	}
}

func TestNewReader_BuildsAReader(t *testing.T) {
	var _ RootsProvider = fakeRoots{}
	var _ ds.SourceReader = (*Reader)(nil)
	r, err := NewReader(fakeRoots{}, fsconfine.Resolve)
	if err != nil || r == nil {
		t.Fatalf("NewReader = %v, %v, want a reader", r, err)
	}
}

func TestConfineFunc_RealJailFitsTheType(t *testing.T) {
	var jail ConfineFunc = fsconfine.Resolve
	tr := newTree(t)
	inside := filepath.Join(tr.ws, "docs", "a.md")
	got, err := jail([]string{tr.ws}, inside)
	if err != nil || got != inside {
		t.Errorf("jail(inside) = %q, %v, want %q and no error", got, err, inside)
	}
	if _, err := jail([]string{tr.ws}, filepath.Join(tr.outside, "secret.md")); err == nil {
		t.Error("jail(outside) gave no error")
	}
}

func TestReader_Read_RelativePath(t *testing.T) {
	tr := newTree(t)
	src := readOK(t, newReader(t, tr.ws), "docs/a.md")
	if src.Ref() != "ref:file:docs/a.md" || src.Path() != "docs/a.md" {
		t.Errorf("ref %q path %q, want ref:file:docs/a.md and docs/a.md", src.Ref(), src.Path())
	}
	if src.Kind() != ds.KindMarkdown || src.Text() != "# A\n\nbody\n" {
		t.Errorf("kind %q text %q", src.Kind(), src.Text())
	}
}

func TestReader_Read_AbsolutePathInsideRoot(t *testing.T) {
	tr := newTree(t)
	src := readOK(t, newReader(t, tr.ws), filepath.Join(tr.ws, "docs", "a.md"))
	if src.Ref() != "ref:file:docs/a.md" {
		t.Errorf("ref = %q, want ref:file:docs/a.md", src.Ref())
	}
}

func TestReader_Read_FileRef(t *testing.T) {
	tr := newTree(t)
	r := newReader(t, tr.ws)
	src := readOK(t, r, "ref:file:docs/a.md")
	if src.Ref() != "ref:file:docs/a.md" || src.Text() != "# A\n\nbody\n" {
		t.Errorf("ref %q text %q", src.Ref(), src.Text())
	}
	if again := readOK(t, r, src.Ref()); again.Ref() != src.Ref() || again.Hash() != src.Hash() {
		t.Errorf("the ref %q does not read back to the same source", src.Ref())
	}
}

func TestReader_Read_KindByExtension(t *testing.T) {
	tr := newTree(t)
	r := newReader(t, tr.ws)
	cases := []struct {
		target string
		kind   ds.SourceKind
	}{
		{"docs/a.md", ds.KindMarkdown},
		{"main.go", ds.KindGo},
		{"notes.txt", ds.KindText},
	}
	for _, c := range cases {
		if got := readOK(t, r, c.target).Kind(); got != c.kind {
			t.Errorf("kind of %s = %q, want %q", c.target, got, c.kind)
		}
	}
}

func TestReader_Read_HashMatchesText(t *testing.T) {
	tr := newTree(t)
	src := readOK(t, newReader(t, tr.ws), "notes.txt")
	if src.Hash() != ds.HashOf("plain notes\n") || src.Hash() != ds.HashOf(src.Text()) {
		t.Errorf("hash %s does not match the text", src.Hash())
	}
}

func TestReader_Read_DotDotIsRefused(t *testing.T) {
	tr := newTree(t)
	r := newReader(t, tr.ws)
	for _, target := range []string{"../outside.md", "docs/../../outside.md", "ref:file:../outside.md", "../nothing.md"} {
		_, err := r.Read(context.Background(), target)
		wantErr(t, err, ErrOutsideWorkspace, filepath.Base(strings.TrimPrefix(target, "ref:file:")))
		if errors.Is(err, ds.ErrSourceNotFound) {
			t.Errorf("%q: an outside path must not look like a missing file", target)
		}
	}
}

func TestReader_Read_AbsoluteOutsideIsRefused(t *testing.T) {
	tr := newTree(t)
	target := filepath.Join(tr.outside, "secret.md")
	_, err := newReader(t, tr.ws).Read(context.Background(), target)
	wantErr(t, err, ErrOutsideWorkspace, target)
}

func TestReader_Read_MissingFileOutsideIsRefused(t *testing.T) {
	tr := newTree(t)
	link(t, tr.outside, filepath.Join(tr.ws, "leakdir"))
	r := newReader(t, tr.ws)
	lexical := []string{"../nothing.md", filepath.Join(tr.outside, "nothing.md")}
	for _, target := range lexical {
		_, err := r.Read(context.Background(), target)
		wantErr(t, err, ErrOutsideWorkspace, target)
		if !errors.Is(err, pathsafe.ErrOutsideGroup) || errors.Is(err, ds.ErrSourceNotFound) {
			t.Errorf("%q: want the pathsafe cause and no missing-file error, got %v", target, err)
		}
	}
	_, err := r.Read(context.Background(), "leakdir/nothing.md")
	wantErr(t, err, ErrOutsideWorkspace, "leakdir/nothing.md")
	if !errors.Is(err, fsconfine.ErrEscapesRoot) || errors.Is(err, ds.ErrSourceNotFound) {
		t.Errorf("a new file behind a link that leads out: want the fsconfine cause, got %v", err)
	}
}

func TestReader_Read_SymlinkOutsideIsRefused(t *testing.T) {
	tr := newTree(t)
	link(t, filepath.Join(tr.outside, "secret.md"), filepath.Join(tr.ws, "leak.md"))
	link(t, tr.outside, filepath.Join(tr.ws, "leakdir"))
	r := newReader(t, tr.ws)
	for _, target := range []string{"leak.md", "leakdir/secret.md"} {
		_, err := r.Read(context.Background(), target)
		wantErr(t, err, ErrOutsideWorkspace, target)
	}
}

func TestReader_Read_SymlinkInsideRootReads(t *testing.T) {
	tr := newTree(t)
	link(t, filepath.Join(tr.ws, "docs", "a.md"), filepath.Join(tr.ws, "alias.md"))
	src := readOK(t, newReader(t, tr.ws), "alias.md")
	if src.Ref() != "ref:file:docs/a.md" {
		t.Errorf("ref = %q, want the ref of the real file ref:file:docs/a.md", src.Ref())
	}
}

func TestReader_Read_RootThroughSymlink(t *testing.T) {
	tr := newTree(t)
	viaLink := filepath.Join(tr.base, "wslink")
	link(t, tr.ws, viaLink)
	r := newReader(t, viaLink)
	for _, target := range []string{"docs/a.md", filepath.Join(viaLink, "docs", "a.md")} {
		if got := readOK(t, r, target).Ref(); got != "ref:file:docs/a.md" {
			t.Errorf("ref of %s = %q, want ref:file:docs/a.md", target, got)
		}
	}
	_, err := r.Read(context.Background(), filepath.Join(viaLink, "..", "outside.md"))
	wantErr(t, err, ErrOutsideWorkspace)
}

func TestReader_Read_SecondRootGivesAbsoluteRef(t *testing.T) {
	tr := newTree(t)
	r := newReader(t, tr.ws, tr.ext)
	target := filepath.Join(tr.ext, "e.md")
	src := readOK(t, r, target)
	want := "ref:file:" + filepath.ToSlash(target)
	if src.Ref() != want || src.Path() != filepath.ToSlash(target) {
		t.Errorf("ref %q path %q, want ref %q", src.Ref(), src.Path(), want)
	}
	if again := readOK(t, r, src.Ref()); again.Hash() != src.Hash() {
		t.Errorf("the ref %q does not read back to the same source", src.Ref())
	}
	_, err := r.Read(context.Background(), "e.md")
	wantErr(t, err, ds.ErrSourceNotFound, "e.md")
}

func TestReader_Read_RangeAndOtherKindsAreErrors(t *testing.T) {
	tr := newTree(t)
	r := newReader(t, tr.ws)
	_, err := r.Read(context.Background(), "ref:file:docs/a.md#L1-3")
	wantErr(t, err, nil, "range", "first delivery")
	_, err = r.Read(context.Background(), "ref:card:CD-1:description")
	wantErr(t, err, nil, `"card"`, "first delivery")
}

func TestReader_Read_EmptyTargetIsInvalid(t *testing.T) {
	tr := newTree(t)
	_, err := newReader(t, tr.ws).Read(context.Background(), "")
	wantErr(t, err, ds.ErrInvalid)
}

func TestReader_Read_MissingFile(t *testing.T) {
	tr := newTree(t)
	_, err := newReader(t, tr.ws).Read(context.Background(), "docs/nothing.md")
	wantErr(t, err, ds.ErrSourceNotFound, "docs/nothing.md")
}

func TestReader_Read_DirectoryIsError(t *testing.T) {
	tr := newTree(t)
	_, err := newReader(t, tr.ws).Read(context.Background(), "docs")
	wantErr(t, err, nil, "docs", "directory")
}

func TestReader_Read_SizeLimit(t *testing.T) {
	tr := newTree(t)
	writeFile(t, filepath.Join(tr.ws, "limit.txt"), strings.Repeat("a", MaxSourceBytes))
	writeFile(t, filepath.Join(tr.ws, "big.txt"), strings.Repeat("a", MaxSourceBytes+1))
	r := newReader(t, tr.ws)
	if got := len(readOK(t, r, "limit.txt").Text()); got != MaxSourceBytes {
		t.Errorf("a file of exactly MaxSourceBytes: text has %d bytes", got)
	}
	_, err := r.Read(context.Background(), "big.txt")
	wantErr(t, err, nil, "big.txt", fmt.Sprint(MaxSourceBytes+1))
}

func TestReader_Read_InvalidUTF8(t *testing.T) {
	tr := newTree(t)
	writeFile(t, filepath.Join(tr.ws, "bad.txt"), "ok \xff\xfe end")
	_, err := newReader(t, tr.ws).Read(context.Background(), "bad.txt")
	wantErr(t, err, nil, "bad.txt", "UTF-8")
}

func TestReader_Read_EmptyFile(t *testing.T) {
	tr := newTree(t)
	writeFile(t, filepath.Join(tr.ws, "empty.txt"), "")
	_, err := newReader(t, tr.ws).Read(context.Background(), "empty.txt")
	wantErr(t, err, ds.ErrInvalid, "empty.txt")
}

func TestReader_Read_RootsProviderError(t *testing.T) {
	offline := errors.New("roots offline")
	r, err := NewReader(fakeRoots{err: offline}, fsconfine.Resolve)
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	_, err = r.Read(context.Background(), "a.md")
	wantErr(t, err, offline, "workspace roots")
}

func TestReader_Read_NoRootsIsError(t *testing.T) {
	_, err := newReader(t).Read(context.Background(), "a.md")
	wantErr(t, err, ds.ErrInvalid, "no workspace root")
}

func TestReader_Read_BadRoots(t *testing.T) {
	tr := newTree(t)
	_, err := newReader(t, "rel/ws").Read(context.Background(), "a.md")
	wantErr(t, err, ds.ErrInvalid, "rel/ws", "absolute")
	missing := filepath.Join(tr.base, "nope")
	_, err = newReader(t, missing).Read(context.Background(), "a.md")
	wantErr(t, err, ds.ErrSourceNotFound, "a.md")
}

func TestReader_Read_FirstRootMissingIsError(t *testing.T) {
	tr := newTree(t)
	missing := filepath.Join(tr.base, "nope")
	_, err := newReader(t, missing, tr.ext).Read(context.Background(), filepath.Join(tr.ext, "e.md"))
	wantErr(t, err, os.ErrNotExist, missing, "resolve the root")
}

func TestReader_Read_DoneContext(t *testing.T) {
	tr := newTree(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := newReader(t, tr.ws).Read(ctx, "docs/a.md")
	wantErr(t, err, context.Canceled)
}

func TestReader_Read_ConfineErrorKeepsTheCause(t *testing.T) {
	tr := newTree(t)
	cause := errors.New("jail says no")
	var gotRoots []string
	var gotPath string
	jail := func(roots []string, p string) (string, error) {
		gotRoots, gotPath = roots, p
		return "", cause
	}
	_, err := newJailReader(t, jail, tr.ws, tr.ext).Read(context.Background(), "ref:file:docs/a.md")
	wantErr(t, err, ErrOutsideWorkspace, "docs/a.md", "jail says no")
	if !errors.Is(err, cause) {
		t.Errorf("error %q does not wrap the cause of the jail", err)
	}
	if gotPath != "docs/a.md" || len(gotRoots) != 2 || gotRoots[0] != tr.ws || gotRoots[1] != tr.ext {
		t.Errorf("the jail got roots %v and path %q, want the two roots and docs/a.md", gotRoots, gotPath)
	}
}

func TestReader_Read_ReadsThePathTheJailReturns(t *testing.T) {
	tr := newTree(t)
	jailed := filepath.Join(tr.ws, "docs", "a.md")
	jail := func([]string, string) (string, error) { return jailed, nil }
	src := readOK(t, newJailReader(t, jail, tr.ws), "notes.txt")
	if src.Text() != "# A\n\nbody\n" || src.Ref() != "ref:file:docs/a.md" {
		t.Errorf("ref %q text %q, want the file that the jail returned", src.Ref(), src.Text())
	}
}

func TestReader_Read_ErrorNamesTheCallerPath(t *testing.T) {
	tr := newTree(t)
	jail := func([]string, string) (string, error) { return filepath.Join(tr.ws, "gone.md"), nil }
	_, err := newJailReader(t, jail, tr.ws).Read(context.Background(), "notes.txt")
	wantErr(t, err, ds.ErrSourceNotFound, "notes.txt")
	if strings.Contains(err.Error(), "gone.md") {
		t.Errorf("error %q names the jail path, want the path of the caller", err)
	}
}

func TestMaxSourceBytes_IsOneMiB(t *testing.T) {
	if MaxSourceBytes != 1048576 {
		t.Errorf("MaxSourceBytes = %d, want 1048576", MaxSourceBytes)
	}
}
