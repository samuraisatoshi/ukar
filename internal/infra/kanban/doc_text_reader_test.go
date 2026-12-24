package kbinfra_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/vault"
	kbinfra "github.com/samuraisatoshi/ukar/internal/infra/kanban"
	vaultinfra "github.com/samuraisatoshi/ukar/internal/infra/vault"
)

// CD-GROOMING-DET-STE-CHECK, task T02: the doc port over the real filesystem vault repository.

func newReader(t *testing.T) (*kbinfra.VaultDocTextReader, string) {
	t.Helper()
	dir := t.TempDir()
	repo, err := vaultinfra.NewFilesystemVaultRepository(dir)
	if err != nil {
		t.Fatal(err)
	}
	return kbinfra.NewVaultDocTextReader(repo), dir
}

func TestVaultDocTextReader_ReadsAnExistingDocAsItIsOnDisk(t *testing.T) {
	r, dir := newReader(t)
	if err := os.MkdirAll(filepath.Join(dir, "11-Domain-Reference"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := "---\ntitle: x\n---\nThe card is ready.\n"
	if err := os.WriteFile(filepath.Join(dir, "11-Domain-Reference", "x.md"), []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}
	text, found, err := r.ReadDocText(context.Background(), "11-Domain-Reference/x.md")
	if err != nil || !found || text != want {
		t.Fatalf("got %q, found %v, err %v; want the file text", text, found, err)
	}
}

// A doc that does not exist is not an error: the doc check of another card owns that case.
func TestVaultDocTextReader_AMissingDocIsNotFoundWithNoError(t *testing.T) {
	r, _ := newReader(t)
	text, found, err := r.ReadDocText(context.Background(), "11-Domain-Reference/missing.md")
	if err != nil || found || text != "" {
		t.Fatalf("got %q, found %v, err %v; want an empty text, not found and no error", text, found, err)
	}
}

// A ref that leaves the vault, and a ref that is a directory, are errors with the ref in the message.
func TestVaultDocTextReader_OtherFailuresAreErrorsWithTheRef(t *testing.T) {
	r, dir := newReader(t)
	if err := os.MkdirAll(filepath.Join(dir, "folder.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"../../etc/passwd.md", "folder.md"} {
		_, found, err := r.ReadDocText(context.Background(), ref)
		if err == nil || found || !strings.Contains(err.Error(), ref) {
			t.Fatalf("ref %q: found %v, err %v; want an error that names the ref", ref, found, err)
		}
	}
}

// The adapter wraps the cause: a caller can still test it.
type failingRaw struct{ err error }

func (f failingRaw) ReadRaw(vault.ReadRawCmd) (string, error) { return "", f.err }

func TestVaultDocTextReader_KeepsTheCauseOfAnError(t *testing.T) {
	cause := errors.New("disk failure")
	_, found, err := kbinfra.NewVaultDocTextReader(failingRaw{err: cause}).ReadDocText(context.Background(), "a.md")
	if found || !errors.Is(err, cause) || !strings.Contains(err.Error(), `"a.md"`) {
		t.Fatalf("found %v, err %v; want the cause wrapped", found, err)
	}
}
