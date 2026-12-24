package memoryindex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

func writeFile(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

const topic = "---\nname: feedback-use-ukar-tools\ndescription: Use the UKAR tools, not the native ones\nmetadata:\n  type: feedback\n---\n\nUse the UKAR tools for files.\n\n**Why:** hooks block the native ones.\n"

func TestEntriesReadsFrontmatterAndTheStartOfTheBody(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "feedback-use-ukar-tools.md", topic)
	es, err := DirSource{Dir: dir}.Entries(context.Background())
	if err != nil || len(es) != 1 {
		t.Fatalf("entries = %v, error = %v", es, err)
	}
	e := es[0]
	if e.File() != "feedback-use-ukar-tools.md" || e.Name() != "feedback-use-ukar-tools" || e.Description() != "Use the UKAR tools, not the native ones" || e.Kind() != ds.KindFeedback {
		t.Fatalf("entry = %q %q %q %q", e.File(), e.Name(), e.Description(), e.Kind())
	}
	if !strings.HasPrefix(e.Opening(), "Use the UKAR tools for files.") || strings.Contains(e.Opening(), "description:") {
		t.Fatalf("opening = %q, want the start of the body and no frontmatter", e.Opening())
	}
}

func TestEntriesSkipsTheIndexFoldersAndOtherFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "feedback-a.md", topic)
	writeFile(t, dir, ds.IndexFile, "# index with no frontmatter")
	writeFile(t, dir, "notes.txt", "not markdown")
	if err := os.Mkdir(filepath.Join(dir, "folder.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	es, err := DirSource{Dir: dir}.Entries(context.Background())
	if err != nil || len(es) != 1 || es[0].File() != "feedback-a.md" {
		t.Fatalf("entries = %v, error = %v: want only feedback-a.md", es, err)
	}
}

func TestEntriesAreSortedByFile(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"c.md", "a.md", "b.md"} {
		writeFile(t, dir, n, topic)
	}
	es, _ := DirSource{Dir: dir}.Entries(context.Background())
	if len(es) != 3 || es[0].File() != "a.md" || es[2].File() != "c.md" {
		t.Fatalf("entries = %v, want a, b, c", es)
	}
}

func TestEntriesReadsWindowsLineEndsAndQuotes(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.md", strings.ReplaceAll("---\nname: \"a\"\ndescription: 'quoted: text'\nmetadata:\n  type: Reference\n---\nBody\n", "\n", "\r\n"))
	es, err := DirSource{Dir: dir}.Entries(context.Background())
	if err != nil || len(es) != 1 || es[0].Name() != "a" || es[0].Description() != "quoted: text" || es[0].Kind() != ds.KindReference || es[0].Opening() != "Body" {
		t.Fatalf("entries = %v, error = %v", es, err)
	}
}

func TestEntriesCutsTheOpeningAtFourHundredCharacters(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.md", "---\nname: a\ndescription: d\nmetadata:\n  type: user\n---\n"+strings.Repeat("ç", 900))
	es, _ := DirSource{Dir: dir}.Entries(context.Background())
	if len(es) != 1 || len([]rune(es[0].Opening())) != OpeningChars || OpeningChars != 400 {
		t.Fatalf("opening has %d characters, want 400", len([]rune(es[0].Opening())))
	}
}

func TestEntriesBadFileIsAnErrorThatNamesIt(t *testing.T) {
	cases := map[string]string{
		"no frontmatter":       "Just text",
		"frontmatter not shut": "---\nname: a\ndescription: d\nmetadata:\n  type: user\n",
		"no type":              "---\nname: a\ndescription: d\n---\nBody",
		"unknown type":         "---\nname: a\ndescription: d\nmetadata:\n  type: note\n---\nBody",
		"no name":              "---\ndescription: d\nmetadata:\n  type: user\n---\nBody",
		"no description":       "---\nname: a\nmetadata:\n  type: user\n---\nBody",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "bad-file.md", text)
			_, err := DirSource{Dir: dir}.Entries(context.Background())
			if err == nil || !strings.Contains(err.Error(), "bad-file.md") {
				t.Fatalf("error = %v, want an error that names bad-file.md", err)
			}
		})
	}
}

func TestEntriesMissingFolderIsAnError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope")
	_, err := DirSource{Dir: missing}.Entries(context.Background())
	if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), missing) {
		t.Fatalf("error = %v, want not-exist with the folder", err)
	}
}

func TestEntriesStopsOnACancelledContext(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.md", topic)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (DirSource{Dir: dir}).Entries(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestEntriesOnlyReads(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.md", topic)
	before, _ := os.ReadDir(dir)
	info, _ := os.Stat(filepath.Join(dir, "a.md"))
	if _, err := (DirSource{Dir: dir}).Entries(context.Background()); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadDir(dir)
	info2, _ := os.Stat(filepath.Join(dir, "a.md"))
	if len(before) != len(after) || !info.ModTime().Equal(info2.ModTime()) {
		t.Fatal("the read changed the folder")
	}
}
