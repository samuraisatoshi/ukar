package vaulthttp

// table_notfound_test.go — CD-VAULT-TABLE-ERR-NOTFOUND-FIX: vault.add-table-row
// and vault.update-table-row must 404 with the real "section not found" message
// on an unknown heading, not fall through to a masked 500 "internal error" (the
// masking happens in httputil.WriteError for any status >=500 — see
// internal/infra/vault/fs_repository.go's scopeToSection).

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTableFixture creates a markdown file with one heading and one table row,
// returning the vault-relative path.
func writeTableFixture(t *testing.T, vaultDir string) string {
	t.Helper()
	content := "## Real Heading\n\n| a | b |\n|---|---|\n| 1 | 2 |\n"
	rel := "table-fixture.md"
	if err := os.WriteFile(filepath.Join(vaultDir, rel), []byte(content), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return rel
}

func TestAddTableRow_UnknownHeading_Returns404NotMasked500(t *testing.T) {
	dir := t.TempDir()
	rel := writeTableFixture(t, dir)
	h := newTestVaultHandlers(t, dir)

	body := `{"path":"` + rel + `","heading":"Nonexistent Heading","values":["3","4"]}`
	r := httptest.NewRequest("POST", "/tools/vault.add-table-row", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.handleAddTableRow(w, r)

	if w.Code != 404 {
		t.Fatalf("want 404, got %d (body=%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "not found") {
		t.Fatalf("expected the real \"not found\" detail in the response, got %s", w.Body.String())
	}
}

// TestReadTable_IndexOutOfRange_Returns400NotMasked500 is the regression test
// for the sibling pattern found during the evaluation round: a caller-supplied
// table index out of range is a client input error, not a server failure — it
// must 400 (vault.ErrInvalidInput), not fall through to a masked 500.
func TestReadTable_IndexOutOfRange_Returns400NotMasked500(t *testing.T) {
	dir := t.TempDir()
	rel := writeTableFixture(t, dir)
	h := newTestVaultHandlers(t, dir)

	body := `{"path":"` + rel + `","heading":"Real Heading","tableIndex":5}`
	r := httptest.NewRequest("POST", "/tools/vault.read-table", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.handleReadTable(w, r)

	if w.Code != 400 {
		t.Fatalf("want 400, got %d (body=%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "out of range") {
		t.Fatalf("expected the real \"out of range\" detail in the response, got %s", w.Body.String())
	}
}

func TestUpdateTableRow_UnknownHeading_Returns404NotMasked500(t *testing.T) {
	dir := t.TempDir()
	rel := writeTableFixture(t, dir)
	h := newTestVaultHandlers(t, dir)

	body := `{"path":"` + rel + `","heading":"Nonexistent Heading","matchColumn":"a","matchValue":"1","updates":{"b":"9"}}`
	r := httptest.NewRequest("POST", "/tools/vault.update-table-row", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.handleUpdateTableRow(w, r)

	if w.Code != 404 {
		t.Fatalf("want 404, got %d (body=%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "not found") {
		t.Fatalf("expected the real \"not found\" detail in the response, got %s", w.Body.String())
	}
}

// TestUpdateTableRow_UnknownColumn_Returns400NotMasked500 is the regression
// test for the sibling pattern found during the evaluation round: an unknown
// matchColumn is a client input error, must 400 (vault.ErrInvalidInput).
func TestUpdateTableRow_UnknownColumn_Returns400NotMasked500(t *testing.T) {
	dir := t.TempDir()
	rel := writeTableFixture(t, dir)
	h := newTestVaultHandlers(t, dir)

	body := `{"path":"` + rel + `","heading":"Real Heading","matchColumn":"nonexistent-column","matchValue":"1","updates":{"b":"9"}}`
	r := httptest.NewRequest("POST", "/tools/vault.update-table-row", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.handleUpdateTableRow(w, r)

	if w.Code != 400 {
		t.Fatalf("want 400, got %d (body=%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "not found") {
		t.Fatalf("expected the real \"not found\" detail in the response, got %s", w.Body.String())
	}
}

// TestUpdateTableRow_NoMatchingRow_Returns404NotMasked500 is the regression
// test for the sibling pattern found during the evaluation round: no row
// matching matchValue is a genuine not-found condition, must 404
// (vault.ErrNotFound).
func TestUpdateTableRow_NoMatchingRow_Returns404NotMasked500(t *testing.T) {
	dir := t.TempDir()
	rel := writeTableFixture(t, dir)
	h := newTestVaultHandlers(t, dir)

	body := `{"path":"` + rel + `","heading":"Real Heading","matchColumn":"a","matchValue":"nonexistent-value","updates":{"b":"9"}}`
	r := httptest.NewRequest("POST", "/tools/vault.update-table-row", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.handleUpdateTableRow(w, r)

	if w.Code != 404 {
		t.Fatalf("want 404, got %d (body=%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "no row") {
		t.Fatalf("expected the real \"no row\" detail in the response, got %s", w.Body.String())
	}
}
