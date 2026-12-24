package filemanager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateFile_TypeScript(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "index.ts")
	res, err := CreateFile(path, "ts", map[string]any{"body": "export const x = 1;"}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.FileType != "ts" {
		t.Errorf("want ts, got %q", res.FileType)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "export const x = 1;") {
		t.Errorf("ts missing body, got: %s", data)
	}
}

func TestCreateFile_TypeScript_EmptyBody(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.ts")
	_, err := CreateFile(path, "ts", map[string]any{}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "export {}") {
		t.Errorf("ts default scaffold missing, got: %s", data)
	}
}

func TestCreateFile_JavaScript(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "index.js")
	res, err := CreateFile(path, "js", map[string]any{"body": "module.exports = {};"}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.FileType != "js" {
		t.Errorf("want js, got %q", res.FileType)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "module.exports") {
		t.Errorf("js missing body, got: %s", data)
	}
}

func TestCreateFile_JavaScript_EmptyBody(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.js")
	_, err := CreateFile(path, "js", map[string]any{}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "'use strict'") {
		t.Errorf("js default scaffold missing, got: %s", data)
	}
}

func TestCreateFile_Python(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "script.py")
	res, err := CreateFile(path, "py", map[string]any{"body": "print('hello')"}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.FileType != "py" {
		t.Errorf("want py, got %q", res.FileType)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "print('hello')") {
		t.Errorf("py missing body, got: %s", data)
	}
}

func TestCreateFile_Kotlin(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Main.kt")
	res, err := CreateFile(path, "kt", map[string]any{
		"package": "com.example",
		"body":    "fun main() {}",
	}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.FileType != "kt" {
		t.Errorf("want kt, got %q", res.FileType)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "package com.example") {
		t.Errorf("kt missing package, got: %s", data)
	}
	if !strings.Contains(string(data), "fun main()") {
		t.Errorf("kt missing body, got: %s", data)
	}
}

func TestCreateFile_Rust(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.rs")
	res, err := CreateFile(path, "rs", map[string]any{"body": "fn main() {}"}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.FileType != "rs" {
		t.Errorf("want rs, got %q", res.FileType)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "fn main()") {
		t.Errorf("rs missing body, got: %s", data)
	}
}

func TestCreateFile_XML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.xml")
	res, err := CreateFile(path, "xml", map[string]any{"version": "1.0"}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.FileType != "xml" {
		t.Errorf("want xml, got %q", res.FileType)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "<root>") {
		t.Errorf("xml missing root element, got: %s", data)
	}
	if !strings.Contains(string(data), "version") {
		t.Errorf("xml missing version key, got: %s", data)
	}
}

func TestCreateFile_Plist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Info.plist")
	res, err := CreateFile(path, "plist", map[string]any{"CFBundleVersion": "1.0"}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.FileType != "plist" {
		t.Errorf("want plist, got %q", res.FileType)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "CFBundleVersion") {
		t.Errorf("plist missing key, got: %s", data)
	}
}

func TestCreateFile_InvalidType(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.txt")
	_, err := CreateFile(path, "csv", map[string]any{}, false)
	if err == nil {
		t.Fatal("expected error for unsupported type, got nil")
	}
	if !strings.Contains(err.Error(), "unsupported file type") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestCreateFile_CreatesParentDirs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "deep", "file.md")
	_, err := CreateFile(path, "md", map[string]any{"title": "Test"}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("file not created: %v", err)
	}
}

func TestCreateFile_ResultFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")
	res, err := CreateFile(path, "json", map[string]any{"x": 1}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Path != path {
		t.Errorf("path: want %q, got %q", path, res.Path)
	}
	if res.SizeBytes <= 0 {
		t.Errorf("expected positive SizeBytes, got %d", res.SizeBytes)
	}
	if res.FileType != "json" {
		t.Errorf("want json, got %q", res.FileType)
	}
}
