package fileformat

import (
	"testing"
)

func TestNestedGet_FlatKey(t *testing.T) {
	doc := map[string]any{"host": "localhost"}
	v, ok := nestedGet(doc, "host")
	if !ok || v != "localhost" {
		t.Fatalf("expected 'localhost', got %v ok=%v", v, ok)
	}
}

func TestNestedGet_DottedPath(t *testing.T) {
	doc := map[string]any{"db": map[string]any{"port": 5432}}
	v, ok := nestedGet(doc, "db.port")
	if !ok || v != 5432 {
		t.Fatalf("expected 5432, got %v ok=%v", v, ok)
	}
}

func TestNestedGet_ArrayIndex(t *testing.T) {
	doc := map[string]any{"servers": []any{
		map[string]any{"host": "a.example"},
		map[string]any{"host": "b.example"},
	}}
	v, ok := nestedGet(doc, "servers.1.host")
	if !ok || v != "b.example" {
		t.Fatalf("expected 'b.example', got %v ok=%v", v, ok)
	}
}

func TestNestedGet_AbsentKey(t *testing.T) {
	doc := map[string]any{"x": 1}
	_, ok := nestedGet(doc, "y")
	if ok {
		t.Fatal("expected absent key to return ok=false")
	}
}

func TestNestedGet_AbsentNestedKey(t *testing.T) {
	doc := map[string]any{"a": map[string]any{"b": 2}}
	_, ok := nestedGet(doc, "a.c")
	if ok {
		t.Fatal("expected absent nested key to return ok=false")
	}
}

func TestNestedGet_ArrayOutOfBounds(t *testing.T) {
	doc := map[string]any{"list": []any{"x"}}
	_, ok := nestedGet(doc, "list.5")
	if ok {
		t.Fatal("expected out-of-bounds to return ok=false")
	}
}

func TestNestedSet_FlatKey(t *testing.T) {
	doc := map[string]any{}
	if err := nestedSet(doc, "key", "val"); err != nil {
		t.Fatal(err)
	}
	if doc["key"] != "val" {
		t.Fatalf("expected 'val', got %v", doc["key"])
	}
}

func TestNestedSet_CreatesIntermediateMaps(t *testing.T) {
	doc := map[string]any{}
	if err := nestedSet(doc, "a.b.c", "deep"); err != nil {
		t.Fatal(err)
	}
	a, _ := doc["a"].(map[string]any)
	b, _ := a["b"].(map[string]any)
	if b["c"] != "deep" {
		t.Fatalf("expected 'deep', got %v", b["c"])
	}
}

func TestNestedSet_OverwriteExistingKey(t *testing.T) {
	doc := map[string]any{"k": "old"}
	if err := nestedSet(doc, "k", "new"); err != nil {
		t.Fatal(err)
	}
	if doc["k"] != "new" {
		t.Fatalf("expected 'new', got %v", doc["k"])
	}
}

func TestNestedSet_ArrayIndex(t *testing.T) {
	doc := map[string]any{"items": []any{
		map[string]any{"enabled": false},
	}}
	if err := nestedSet(doc, "items.0.enabled", "true"); err != nil {
		t.Fatal(err)
	}
	items := doc["items"].([]any)
	m := items[0].(map[string]any)
	if m["enabled"] != "true" {
		t.Fatalf("expected 'true', got %v", m["enabled"])
	}
}

func TestNestedSet_ArrayOutOfBounds_ReturnsError(t *testing.T) {
	doc := map[string]any{"list": []any{"x"}}
	if err := nestedSet(doc, "list.99.key", "v"); err == nil {
		t.Fatal("expected error for out-of-bounds array index")
	}
}

func TestNestedSet_ScalarDescendError(t *testing.T) {
	doc := map[string]any{"scalar": "hello"}
	if err := nestedSet(doc, "scalar.child", "v"); err == nil {
		t.Fatal("expected error when descending into scalar")
	}
}
