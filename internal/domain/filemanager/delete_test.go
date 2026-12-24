package filemanager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeleteFile_ExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := DeleteFile(path, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Deleted {
		t.Error("want Deleted=true")
	}
	if res.WasDirectory {
		t.Error("want WasDirectory=false")
	}
	if res.Path != path {
		t.Errorf("want Path=%q, got %q", path, res.Path)
	}
	if _, serr := os.Stat(path); !os.IsNotExist(serr) {
		t.Error("file should not exist after delete")
	}
}

func TestDeleteFile_EmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "emptydir")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := DeleteFile(target, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Deleted {
		t.Error("want Deleted=true")
	}
	if !res.WasDirectory {
		t.Error("want WasDirectory=true")
	}
}

func TestDeleteFile_NonEmptyDir_Recursive(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "nonempty")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := DeleteFile(target, true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Deleted {
		t.Error("want Deleted=true")
	}
	if !res.WasDirectory {
		t.Error("want WasDirectory=true")
	}
	if _, serr := os.Stat(target); !os.IsNotExist(serr) {
		t.Error("directory should not exist after recursive delete")
	}
}

func TestDeleteFile_NonEmptyDir_NoRecursive(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "nonempty")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := DeleteFile(target, false)
	if err == nil {
		t.Fatal("want error for non-empty dir with recursive=false, got nil")
	}
	if !strings.Contains(err.Error(), "not empty") {
		t.Errorf("want 'not empty' in error, got %q", err.Error())
	}
}

func TestDeleteFile_NonExistentPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ghost.txt")
	res, err := DeleteFile(path, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Deleted {
		t.Error("want Deleted=false for non-existent path")
	}
	if res.Path != path {
		t.Errorf("want Path=%q, got %q", path, res.Path)
	}
}

func TestDeleteFile_BlockedPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secret.env")
	if err := os.WriteFile(path, []byte("SECRET=x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := DeleteFile(path, false)
	if err == nil {
		t.Fatal("want error for blocked path, got nil")
	}
	if !strings.Contains(err.Error(), "blocked") {
		t.Errorf("want 'blocked' in error, got %q", err.Error())
	}
}
