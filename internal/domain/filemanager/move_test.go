package filemanager

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMoveFile(t *testing.T) {
	t.Run("rename in same directory", func(t *testing.T) {
		dir := t.TempDir()
		from := filepath.Join(dir, "source.txt")
		to := filepath.Join(dir, "renamed.txt")
		if err := os.WriteFile(from, []byte("content"), 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := MoveFile(from, to, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.From != from || res.To != to {
			t.Errorf("result paths mismatch: %+v", res)
		}
		if _, err := os.Stat(from); !os.IsNotExist(err) {
			t.Error("source should no longer exist")
		}
		data, _ := os.ReadFile(to)
		if string(data) != "content" {
			t.Errorf("unexpected dest content: %q", data)
		}
	})

	t.Run("move to new subdirectory", func(t *testing.T) {
		dir := t.TempDir()
		from := filepath.Join(dir, "file.txt")
		to := filepath.Join(dir, "sub", "deep", "file.txt")
		if err := os.WriteFile(from, []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := MoveFile(from, to, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		data, _ := os.ReadFile(to)
		if string(data) != "hello" {
			t.Errorf("unexpected dest content: %q", data)
		}
	})

	t.Run("dest exists overwrite false returns ErrFileExists", func(t *testing.T) {
		dir := t.TempDir()
		from := filepath.Join(dir, "src.txt")
		to := filepath.Join(dir, "dst.txt")
		if err := os.WriteFile(from, []byte("src"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, []byte("dst"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := MoveFile(from, to, false)
		if !errors.Is(err, ErrFileExists) {
			t.Fatalf("want ErrFileExists, got %v", err)
		}
	})

	t.Run("dest exists overwrite true replaces dest", func(t *testing.T) {
		dir := t.TempDir()
		from := filepath.Join(dir, "src.txt")
		to := filepath.Join(dir, "dst.txt")
		if err := os.WriteFile(from, []byte("new"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := MoveFile(from, to, true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.Overwrite {
			t.Error("expected Overwrite=true")
		}
		data, _ := os.ReadFile(to)
		if string(data) != "new" {
			t.Errorf("expected 'new', got %q", data)
		}
	})

	t.Run("source does not exist returns error", func(t *testing.T) {
		dir := t.TempDir()
		from := filepath.Join(dir, "missing.txt")
		to := filepath.Join(dir, "dst.txt")
		_, err := MoveFile(from, to, false)
		if err == nil {
			t.Fatal("expected error for missing source")
		}
	})

	t.Run("blocked from path returns error", func(t *testing.T) {
		dir := t.TempDir()
		from := filepath.Join(dir, "id_rsa")
		to := filepath.Join(dir, "dst.txt")
		if err := os.WriteFile(from, []byte("key"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := MoveFile(from, to, false)
		if err == nil {
			t.Fatal("expected error for blocked from path")
		}
	})

	t.Run("blocked to path returns error", func(t *testing.T) {
		dir := t.TempDir()
		from := filepath.Join(dir, "src.txt")
		to := filepath.Join(dir, "secret.pem")
		if err := os.WriteFile(from, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := MoveFile(from, to, false)
		if err == nil {
			t.Fatal("expected error for blocked to path")
		}
	})
}
