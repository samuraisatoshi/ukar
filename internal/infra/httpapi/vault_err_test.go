package httpapi_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/vault"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// stubVaultSvc is a minimal VaultSvc that returns a configured error.
type stubVaultSvc struct{ err error }

func (s *stubVaultSvc) ReadSection(_ vault.ReadSectionCmd) (*vault.VaultSection, error) {
	return nil, s.err
}
func (s *stubVaultSvc) WriteSection(_ vault.WriteSectionCmd) (*vault.VaultSection, error) {
	return nil, s.err
}
func (s *stubVaultSvc) ReadFrontmatter(_ vault.ReadFrontmatterCmd) (*vault.VaultFrontmatter, error) {
	return nil, s.err
}
func (s *stubVaultSvc) WriteFrontmatter(_ vault.WriteFrontmatterCmd) (*vault.VaultFrontmatter, error) {
	return nil, s.err
}
func (s *stubVaultSvc) CreateDocument(_ vault.CreateDocumentCmd) (*vault.VaultDocument, error) {
	return nil, s.err
}
func (s *stubVaultSvc) ListDocuments(_ vault.ListDocumentsCmd) ([]vault.VaultDocument, error) {
	return nil, s.err
}
func (s *stubVaultSvc) Search(_ vault.SearchCmd) ([]vault.SearchResult, error) {
	return nil, s.err
}
func (s *stubVaultSvc) ReadTable(_ vault.ReadTableCmd) (*vault.VaultTable, error) {
	return nil, s.err
}
func (s *stubVaultSvc) AddTableRow(_ vault.AddTableRowCmd) (*vault.VaultTable, error) {
	return nil, s.err
}
func (s *stubVaultSvc) UpdateTableRow(_ vault.UpdateTableRowCmd) (*vault.VaultTable, error) {
	return nil, s.err
}
func (s *stubVaultSvc) ReadRaw(_ vault.ReadRawCmd) (string, error) {
	return "", s.err
}

// TestVaultErr_GenericError asserts that a non-ErrInvalidInput error results in
// HTTP 500 WITHOUT recursion/stack overflow.
func TestVaultErr_GenericError(t *testing.T) {
	genericErr := fmt.Errorf("unexpected storage failure")
	h := httpapi.NewVaultHandlers(httpapi.VaultDeps{Svc: &stubVaultSvc{err: genericErr}})

	mux := http.NewServeMux()
	h.Register(mux)

	// POST to a vault endpoint with a minimal valid JSON body so the handler
	// reaches the service call and then routes through vaultErr.
	body := `{"path":"test.md","headingPath":"Section"}`
	req := httptest.NewRequest(http.MethodPost, "/tools/vault.read-section",
		strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()

	// A stack overflow would panic; the test runner would catch it as a failure.
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rr.Code)
	}
}

// TestVaultErr_InvalidInput asserts that ErrInvalidInput yields HTTP 400.
func TestVaultErr_InvalidInput(t *testing.T) {
	invErr := &vault.ErrInvalidInput{Msg: "bad input"}
	h := httpapi.NewVaultHandlers(httpapi.VaultDeps{Svc: &stubVaultSvc{err: invErr}})

	mux := http.NewServeMux()
	h.Register(mux)

	body := `{"path":"test.md","headingPath":"Section"}`
	req := httptest.NewRequest(http.MethodPost, "/tools/vault.read-section",
		strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()

	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rr.Code)
	}
}
