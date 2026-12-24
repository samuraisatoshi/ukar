package vaulthttp

// cd717_vault_test.go — CD-717 errmap tests for vault package.

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/vault"
)

func TestVaultErr_NotFoundSentinel_Returns404(t *testing.T) {
	err := fmt.Errorf("wrap: %w", vault.ErrNotFound)
	rec := httptest.NewRecorder()
	vaultErr(rec, err)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", rec.Code)
	}
}

func TestVaultErr_GenericError_Returns500(t *testing.T) {
	rec := httptest.NewRecorder()
	vaultErr(rec, errors.New("io error reading file"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d", rec.Code)
	}
}
