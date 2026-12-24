package filemanager

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateFile_ErrFileExists(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "existing.txt")
	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := CreateFile(path, "raw", map[string]any{"body": "new"}, false)
	if !errors.Is(err, ErrFileExists) {
		t.Fatalf("want ErrFileExists, got %v", err)
	}
}

func TestCreateFile_OverwriteTrue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "existing.txt")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := CreateFile(path, "raw", map[string]any{"body": "new"}, true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Overwrite != true {
		t.Error("expected Overwrite=true")
	}
	got, _ := os.ReadFile(path)
	if string(got) != "new" {
		t.Errorf("expected 'new', got %q", got)
	}
}

func TestCreateFile_TypeInferredFromExtension(t *testing.T) {
	cases := []struct {
		ext      string
		wantType string
	}{
		{".json", "json"},
		{".yaml", "yaml"},
		{".yml", "yaml"},
		{".toml", "toml"},
		{".md", "md"},
		{".go", "go"},
		{".ts", "ts"},
		{".tsx", "ts"},
		{".js", "js"},
		{".jsx", "js"},
		{".py", "py"},
		{".kt", "kt"},
		{".rs", "rs"},
		{".xml", "xml"},
		{".plist", "plist"},
		{".unknown", "raw"},
	}
	for _, tc := range cases {
		t.Run(tc.ext, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "file"+tc.ext)
			res, err := CreateFile(path, "", map[string]any{"body": "x"}, false)
			if err != nil {
				t.Fatalf("ext=%s: unexpected error: %v", tc.ext, err)
			}
			if res.FileType != tc.wantType {
				t.Errorf("ext=%s: want type %q, got %q", tc.ext, tc.wantType, res.FileType)
			}
		})
	}
}

func TestCreateFile_JSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")
	res, err := CreateFile(path, "json", map[string]any{"key": "value"}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.FileType != "json" {
		t.Errorf("want json, got %q", res.FileType)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"key"`) {
		t.Errorf("json missing key, got: %s", data)
	}
}

func TestCreateFile_YAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.yaml")
	res, err := CreateFile(path, "yaml", map[string]any{"name": "test"}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.FileType != "yaml" {
		t.Errorf("want yaml, got %q", res.FileType)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "name:") {
		t.Errorf("yaml missing key, got: %s", data)
	}
}

func TestCreateFile_TOML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.toml")
	res, err := CreateFile(path, "toml", map[string]any{"version": "1.0"}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.FileType != "toml" {
		t.Errorf("want toml, got %q", res.FileType)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "version") {
		t.Errorf("toml missing key, got: %s", data)
	}
}

func TestCreateFile_Markdown(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "README.md")
	res, err := CreateFile(path, "md", map[string]any{"title": "Hello", "body": "World"}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.FileType != "md" {
		t.Errorf("want md, got %q", res.FileType)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "# Hello") {
		t.Errorf("md missing title, got: %s", data)
	}
	if !strings.Contains(string(data), "World") {
		t.Errorf("md missing body, got: %s", data)
	}
}

func TestCreateFile_Go(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	res, err := CreateFile(path, "go", map[string]any{"package": "main"}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.FileType != "go" {
		t.Errorf("want go, got %q", res.FileType)
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "package main") {
		t.Errorf("go missing package decl, got: %s", data)
	}
}

func TestCreateFile_Raw(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "output.bin")
	res, err := CreateFile(path, "raw", map[string]any{"body": "hello raw"}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.FileType != "raw" {
		t.Errorf("want raw, got %q", res.FileType)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "hello raw" {
		t.Errorf("want 'hello raw', got %q", data)
	}
}
