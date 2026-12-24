package fileformat

import (
	"os"
	"path/filepath"
	"testing"
)

// ── YAML ──────────────────────────────────────────────────────────────────────

func TestYAMLGet_FlatKey(t *testing.T) {
	f := writeTempFile(t, "host: localhost\nport: 5432\n")
	res, err := YAMLGet(f, "host")
	if err != nil {
		t.Fatal(err)
	}
	if res.Value != "localhost" {
		t.Fatalf("expected 'localhost', got %q", res.Value)
	}
}

func TestYAMLGet_NestedKey(t *testing.T) {
	f := writeTempFile(t, "db:\n  host: pg.local\n")
	res, err := YAMLGet(f, "db.host")
	if err != nil {
		t.Fatal(err)
	}
	if res.Value != "pg.local" {
		t.Fatalf("expected 'pg.local', got %q", res.Value)
	}
}

func TestYAMLGet_AbsentKey_ReturnsEmpty(t *testing.T) {
	f := writeTempFile(t, "key: val\n")
	res, err := YAMLGet(f, "missing")
	if err != nil {
		t.Fatal(err)
	}
	if res.Value != "" {
		t.Fatalf("expected empty value for absent key, got %q", res.Value)
	}
}

func TestYAMLGet_AnchorBomb_Rejected(t *testing.T) {
	bomb := "a: &a x\nb: *a\nc: *a\nd: *a\ne: *a\nf: *a\ng: *a\nh: *a\ni: *a\nj: *a\nk: *a\nl: *a\n"
	f := writeTempFile(t, bomb)
	_, err := YAMLGet(f, "a")
	if err == nil {
		t.Fatal("expected anchor bomb to be rejected")
	}
}

func TestYAMLSet_CreatesKey(t *testing.T) {
	f := writeTempFile(t, "existing: yes\n")
	_, err := YAMLSet(f, "new_key", "new_val")
	if err != nil {
		t.Fatal(err)
	}
	res, err := YAMLGet(f, "new_key")
	if err != nil {
		t.Fatal(err)
	}
	if res.Value != "new_val" {
		t.Fatalf("expected 'new_val', got %q", res.Value)
	}
}

func TestYAMLSet_OverwriteKey(t *testing.T) {
	f := writeTempFile(t, "k: old\n")
	if _, err := YAMLSet(f, "k", "new"); err != nil {
		t.Fatal(err)
	}
	res, _ := YAMLGet(f, "k")
	if res.Value != "new" {
		t.Fatalf("expected 'new', got %q", res.Value)
	}
}

func TestYAMLSet_NestedPath(t *testing.T) {
	f := writeTempFile(t, "server:\n  host: old\n")
	if _, err := YAMLSet(f, "server.host", "new-host"); err != nil {
		t.Fatal(err)
	}
	res, _ := YAMLGet(f, "server.host")
	if res.Value != "new-host" {
		t.Fatalf("expected 'new-host', got %q", res.Value)
	}
}

// ── JSON ──────────────────────────────────────────────────────────────────────

func TestJSONGet_FlatKey(t *testing.T) {
	f := writeTempFile(t, `{"name":"alice","age":30}`)
	res, err := JSONGet(f, "name")
	if err != nil {
		t.Fatal(err)
	}
	if res.Value != "alice" {
		t.Fatalf("expected 'alice', got %q", res.Value)
	}
}

func TestJSONGet_NestedKey(t *testing.T) {
	f := writeTempFile(t, `{"db":{"host":"pg.local"}}`)
	res, err := JSONGet(f, "db.host")
	if err != nil {
		t.Fatal(err)
	}
	if res.Value != "pg.local" {
		t.Fatalf("expected 'pg.local', got %q", res.Value)
	}
}

func TestJSONGet_AbsentKey_ReturnsEmpty(t *testing.T) {
	f := writeTempFile(t, `{"x":1}`)
	res, err := JSONGet(f, "y")
	if err != nil {
		t.Fatal(err)
	}
	if res.Value != "" {
		t.Fatalf("expected empty, got %q", res.Value)
	}
}

func TestJSONSet_CreatesKey(t *testing.T) {
	f := writeTempFile(t, `{"existing":true}`)
	if _, err := JSONSet(f, "new_key", "hello"); err != nil {
		t.Fatal(err)
	}
	res, _ := JSONGet(f, "new_key")
	if res.Value != "hello" {
		t.Fatalf("expected 'hello', got %q", res.Value)
	}
}

func TestJSONSet_OverwriteKey(t *testing.T) {
	f := writeTempFile(t, `{"k":"old"}`)
	if _, err := JSONSet(f, "k", "new"); err != nil {
		t.Fatal(err)
	}
	res, _ := JSONGet(f, "k")
	if res.Value != "new" {
		t.Fatalf("expected 'new', got %q", res.Value)
	}
}

func TestJSONSet_NestedPath(t *testing.T) {
	f := writeTempFile(t, `{"server":{"port":"8080"}}`)
	if _, err := JSONSet(f, "server.port", "9090"); err != nil {
		t.Fatal(err)
	}
	res, _ := JSONGet(f, "server.port")
	if res.Value != "9090" {
		t.Fatalf("expected '9090', got %q", res.Value)
	}
}

// ── helpers ───────────────────────────────────────────────────────────────────

func writeTempFile(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	fp := filepath.Join(dir, "testfile")
	if err := os.WriteFile(fp, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return fp
}
