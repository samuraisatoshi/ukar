package artifactfs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/artifact"
	"github.com/samuraisatoshi/ukar/internal/app/ref"
)

var owner = ref.Scope{WorkspaceID: "WS", SessionID: "S1"}

type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.b.Write(p) }
func (l *logBuf) String() string              { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

func newDir(t *testing.T) (*Dir, string, *logBuf) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "artifacts")
	logs := &logBuf{}
	d, err := New(root, slog.New(slog.NewTextHandler(logs, nil)))
	must(t, err)
	return d, root, logs
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestNew_Permissions(t *testing.T) {
	root := filepath.Join(t.TempDir(), "loose")
	must(t, os.MkdirAll(root, 0o755))
	d, err := New(root, slog.Default())
	must(t, err)
	if fi, _ := os.Stat(root); fi.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %o, want 700", fi.Mode().Perm())
	}
	must(t, d.Write(artifact.Meta{ID: "0123456789abcdef", WorkspaceID: "WS"}, "x"))
	for _, ext := range []string{textExt, metaExt} {
		fi, err := os.Stat(filepath.Join(root, "0123456789abcdef"+ext))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v err %v, want 600", ext, fi.Mode().Perm(), err)
		}
	}
	if _, err := New("", slog.Default()); err == nil {
		t.Fatal("empty root must fail")
	}
	if _, err := New(root, nil); err == nil {
		t.Fatal("nil logger must fail")
	}
}

func TestDir_CRUD(t *testing.T) {
	d, _, _ := newDir(t)
	m := artifact.Meta{ID: "00000000000000aa", Kind: "bash", WorkspaceID: "WS", Size: 3, Created: time.Unix(5, 0).UTC()}
	must(t, d.Write(m, "abc"))
	list, err := d.List()
	if err != nil || len(list) != 1 || list[0] != m {
		t.Fatalf("list %v %v", list, err)
	}
	if text, err := d.ReadText(m.ID); err != nil || text != "abc" {
		t.Fatalf("text %q %v", text, err)
	}
	must(t, d.Delete(m.ID))
	must(t, d.Delete(m.ID))
	if _, err := d.ReadText(m.ID); !errors.Is(err, artifact.ErrBlobNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

func TestDir_QuarantinesBadMetadata(t *testing.T) {
	d, root, logs := newDir(t)
	good := artifact.Meta{ID: "00000000000000aa", WorkspaceID: "WS", Size: 3}
	must(t, d.Write(good, "abc"))
	bad := map[string]string{
		"00000000000000bb.json": "{SECRET-CONTENT",
		"00000000000000cc.json": `{"id":"00000000000000dd","note":"SECRET-CONTENT"}`,
	}
	for name, body := range bad {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0o600))
	}
	unreadable := "00000000000000ee.json"
	if os.Geteuid() != 0 {
		must(t, os.WriteFile(filepath.Join(root, unreadable), []byte("SECRET-CONTENT"), 0o000))
		bad[unreadable] = ""
	}
	list, err := d.List()
	if err != nil || len(list) != 1 || list[0].ID != good.ID {
		t.Fatalf("list must skip bad metadata: %v %v", list, err)
	}
	for name := range bad {
		if _, err := os.Stat(filepath.Join(root, quarantineDir, name)); err != nil {
			t.Fatalf("%s not quarantined: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s still in the root", name)
		}
		if !strings.Contains(logs.String(), name) {
			t.Fatalf("log lacks file name %s: %s", name, logs)
		}
	}
	if strings.Contains(logs.String(), "SECRET-CONTENT") {
		t.Fatalf("log leaks file content: %s", logs)
	}

	s, err := artifact.NewStore(d, artifact.Options{})
	must(t, err)
	if _, err := s.Put(context.Background(), owner, "t", "new\n"); err != nil {
		t.Fatalf("put after quarantine: %v", err)
	}
}

func TestDir_Orphans(t *testing.T) {
	d, root, _ := newDir(t)
	must(t, d.Write(artifact.Meta{ID: "00000000000000aa", WorkspaceID: "WS"}, "kept"))
	must(t, os.WriteFile(filepath.Join(root, "00000000000000bb.txt"), []byte("orphan"), 0o600))
	must(t, os.WriteFile(filepath.Join(root, ".tmp-123"), []byte("tmp"), 0o600))
	must(t, os.WriteFile(filepath.Join(root, "notes.txt"), []byte("foreign"), 0o600))
	orphans, err := d.Orphans()
	must(t, err)
	got := map[string]int64{}
	for _, o := range orphans {
		got[o.Name] = o.Size
	}
	if len(got) != 2 || got["00000000000000bb.txt"] != 6 || got[".tmp-123"] != 3 {
		t.Fatalf("orphans %v", got)
	}
	for _, name := range []string{"00000000000000aa.txt", "../x.txt", "notes.txt"} {
		if err := d.DeleteOrphan(name); err == nil {
			t.Fatalf("DeleteOrphan(%q) must be refused", name)
		}
	}
	must(t, d.DeleteOrphan(".tmp-123"))
}

// The store tests below run the real policy over the real files (one injected clock for TTL and orphan age).
func TestStoreOverDir_SizeMismatchQuarantines(t *testing.T) {
	d, root, logs := newDir(t)
	s, err := artifact.NewStore(d, artifact.Options{})
	must(t, err)
	r, err := s.Put(context.Background(), owner, "t", "hello world\n")
	must(t, err)
	_, id, _ := ref.Parse(r)
	must(t, os.WriteFile(filepath.Join(root, id+textExt), []byte("hello\n"), 0o600))
	if _, err := s.Read(context.Background(), owner, id, 0, 0); err == nil || errors.Is(err, ref.ErrExpired) {
		t.Fatalf("size mismatch must fail with a distinct error: %v", err)
	}
	for _, ext := range []string{metaExt, textExt} {
		if _, err := os.Stat(filepath.Join(root, quarantineDir, id+ext)); err != nil {
			t.Fatalf("%s%s not quarantined: %v", id, ext, err)
		}
	}
	if !strings.Contains(logs.String(), id+textExt) || strings.Contains(logs.String(), "hello") {
		t.Fatalf("log must name the file and never the content: %s", logs)
	}
	if _, err := s.Read(context.Background(), owner, id, 0, 0); !errors.Is(err, ref.ErrExpired) {
		t.Fatalf("quarantined ref must be gone: %v", err)
	}
}

func TestStoreOverDir(t *testing.T) {
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(dt time.Duration) { mu.Lock(); now = now.Add(dt); mu.Unlock() }
	born := map[string]time.Time{}
	statTime := func(name string, _ fs.FileInfo) time.Time {
		mu.Lock()
		defer mu.Unlock()
		if t, ok := born[name]; ok {
			return t
		}
		return now
	}
	root := filepath.Join(t.TempDir(), "artifacts")
	d, err := New(root, slog.New(slog.NewTextHandler(io.Discard, nil)), WithStatTime(statTime))
	must(t, err)
	ctx := context.Background()

	var b strings.Builder
	for i := 0; b.Len() < 100*1024; i++ {
		fmt.Fprintf(&b, "%06d linha ç\n", i)
	}
	big := b.String()
	orphan := filepath.Join(root, "00000000000000ff.txt")
	must(t, os.WriteFile(orphan, []byte("crash"), 0o600))
	born["00000000000000ff.txt"] = now.Add(-30 * time.Minute)
	// The quota holds two payloads plus the orphan, so the third Put drops only the oldest.
	s, err := artifact.NewStore(d, artifact.Options{Clock: clock, MaxBytes: int64(2*len(big) + 5)})
	must(t, err)

	r1, err := s.Put(ctx, owner, "bash", big)
	must(t, err)
	_, id1, _ := ref.Parse(r1)
	var got strings.Builder
	for off := 0; ; {
		c, err := s.Read(ctx, owner, id1, off, 0)
		must(t, err)
		got.WriteString(c.Text)
		if c.NextOffset == nil {
			break
		}
		off = *c.NextOffset
	}
	if got.String() != big {
		t.Fatalf("rejoined %d bytes, want %d", got.Len(), len(big))
	}
	r2, err := s.Put(ctx, owner, "bash", big)
	must(t, err)
	r3, err := s.Put(ctx, owner, "bash", big)
	must(t, err)
	if _, err := s.Read(ctx, owner, id1, 0, 0); !errors.Is(err, ref.ErrExpired) {
		t.Fatalf("oldest should be evicted by quota: %v", err)
	}
	_, id2, _ := ref.Parse(r2)
	_, id3, _ := ref.Parse(r3)
	must(t, os.Remove(filepath.Join(root, id2+textExt)))
	if _, err := s.Read(ctx, owner, id2, 0, 0); !errors.Is(err, ref.ErrExpired) {
		t.Fatalf("dangling text: %v", err)
	}
	must(t, s.Sweep(ctx))
	if _, err := os.Stat(orphan); err != nil {
		t.Fatalf("young orphan deleted: %v", err)
	}
	advance(31 * time.Minute)
	must(t, s.Sweep(ctx))
	if _, err := os.Stat(orphan); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphan older than 1 h kept: %v", err)
	}
	advance(24 * time.Hour)
	if _, err := s.Read(ctx, owner, id3, 0, 0); !errors.Is(err, ref.ErrExpired) {
		t.Fatalf("expired: %v", err)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Fatalf("store dir not empty: %d entries", len(entries))
	}
}
