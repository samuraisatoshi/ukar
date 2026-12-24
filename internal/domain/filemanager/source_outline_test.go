package filemanager

import (
	"errors"
	"strings"
	"testing"
)

// sourceLines builds file content with exactly n \n-terminated lines, so
// TotalLines threshold arithmetic (outlineMinSourceLines) is exercised
// precisely at the boundary.
func sourceLines(n int) string {
	return strings.Repeat("x\n", n)
}

// ── Rule 1: unrecognized source extension → ok=false, err=nil ──────────────

func TestTryReadSourceOutline_UnrecognizedExtension_ReturnsFalse(t *testing.T) {
	abs := writeTempFile(t, "big.txt", sourceLines(60))

	fakeDomainMap := func(_, _ string) ([]DomainMapSymbolInfo, error) {
		return []DomainMapSymbolInfo{{Name: "Foo", Kind: "func", StartLine: 3, EndLine: 8}}, nil
	}
	fakeLSP := func(_ string) ([]SymbolInfo, error) {
		return []SymbolInfo{{Name: "Foo", Kind: "func", StartLine: 3}}, nil
	}

	result, ok, err := TryReadSourceOutline(abs, "ws", fakeDomainMap, fakeLSP)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ok {
		t.Fatalf("expected ok=false for .txt extension, got ok=true result=%+v", result)
	}
}

// ── Rule 2: source file <=50 lines → ok=false, err=nil, even with symbols ──

func TestTryReadSourceOutline_SmallSourceFile_ReturnsFalse(t *testing.T) {
	abs := writeTempFile(t, "small.go", sourceLines(49)) // 49 "\n" + 1 = 50 total lines (boundary)

	fakeDomainMap := func(_, _ string) ([]DomainMapSymbolInfo, error) {
		return []DomainMapSymbolInfo{{Name: "Foo", Kind: "func", StartLine: 3, EndLine: 8}}, nil
	}
	fakeLSP := func(_ string) ([]SymbolInfo, error) {
		return []SymbolInfo{{Name: "Foo", Kind: "func", StartLine: 3}}, nil
	}

	result, ok, err := TryReadSourceOutline(abs, "ws", fakeDomainMap, fakeLSP)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ok {
		t.Fatalf("expected ok=false for <=50-line file, got ok=true result=%+v", result)
	}
}

// ── Rule 3: domain map hit → ok=true, Tier 2 (lsp) must NOT be called ──────

func TestTryReadSourceOutline_DomainMapHit_ReturnsOutlineWithoutCallingLSP(t *testing.T) {
	abs := writeTempFile(t, "big.go", sourceLines(60)) // 61 total lines

	fakeDomainMap := func(_, _ string) ([]DomainMapSymbolInfo, error) {
		return []DomainMapSymbolInfo{{Name: "Foo", Kind: "func", FQN: "pkg.Foo", StartLine: 3, EndLine: 8}}, nil
	}
	lspCalled := false
	fakeLSP := func(_ string) ([]SymbolInfo, error) {
		lspCalled = true
		return []SymbolInfo{{Name: "Bar", Kind: "func", StartLine: 10}}, nil
	}

	result, ok, err := TryReadSourceOutline(abs, "ws", fakeDomainMap, fakeLSP)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ok {
		t.Fatalf("expected ok=true when domain map returns entities")
	}
	if !result.IsOutline {
		t.Errorf("expected IsOutline=true, got false")
	}
	if len(result.Outline) == 0 {
		t.Errorf("expected non-empty Outline, got empty")
	}
	if lspCalled {
		t.Errorf("Tier 1 (domain map) resolved the outline — LSP (Tier 2) must not have been called")
	}
}

// ── Rule 4: domain map empty/erroring → falls back to LSP ──────────────────

func TestTryReadSourceOutline_DomainMapEmpty_FallsBackToLSP(t *testing.T) {
	abs := writeTempFile(t, "big.go", sourceLines(60))

	fakeDomainMap := func(_, _ string) ([]DomainMapSymbolInfo, error) {
		return nil, nil // no entities, no error
	}
	fakeLSP := func(_ string) ([]SymbolInfo, error) {
		return []SymbolInfo{{Name: "Bar", Kind: "func", StartLine: 10}}, nil
	}

	result, ok, err := TryReadSourceOutline(abs, "ws", fakeDomainMap, fakeLSP)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ok {
		t.Fatalf("expected ok=true from LSP fallback when domain map is empty")
	}
	if !result.IsOutline || len(result.Outline) == 0 {
		t.Errorf("expected non-empty outline from LSP fallback, got %+v", result)
	}
}

func TestTryReadSourceOutline_DomainMapErrors_FallsBackToLSP(t *testing.T) {
	abs := writeTempFile(t, "big.go", sourceLines(60))

	fakeDomainMap := func(_, _ string) ([]DomainMapSymbolInfo, error) {
		return nil, errors.New("domain map not analyzed")
	}
	fakeLSP := func(_ string) ([]SymbolInfo, error) {
		return []SymbolInfo{{Name: "Bar", Kind: "func", StartLine: 10}}, nil
	}

	result, ok, err := TryReadSourceOutline(abs, "ws", fakeDomainMap, fakeLSP)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ok {
		t.Fatalf("expected ok=true from LSP fallback when domain map errors")
	}
	if len(result.Outline) == 0 {
		t.Errorf("expected non-empty outline from LSP fallback")
	}
}

// ── Rule 5: neither tier has symbols → ok=false, err=nil (never an error) ──

func TestTryReadSourceOutline_NeitherTierConfigured_ReturnsFalse(t *testing.T) {
	abs := writeTempFile(t, "big.go", sourceLines(60))

	result, ok, err := TryReadSourceOutline(abs, "ws", nil, nil)
	if err != nil {
		t.Fatalf("expected no error when neither tier is configured, got: %v", err)
	}
	if ok {
		t.Fatalf("expected ok=false when neither tier is configured, got result=%+v", result)
	}
}

func TestTryReadSourceOutline_BothTiersEmpty_ReturnsFalse(t *testing.T) {
	abs := writeTempFile(t, "big.go", sourceLines(60))

	fakeDomainMap := func(_, _ string) ([]DomainMapSymbolInfo, error) {
		return []DomainMapSymbolInfo{}, nil
	}
	fakeLSP := func(_ string) ([]SymbolInfo, error) {
		return []SymbolInfo{}, nil
	}

	result, ok, err := TryReadSourceOutline(abs, "ws", fakeDomainMap, fakeLSP)
	if err != nil {
		t.Fatalf("expected no error when both tiers return empty, got: %v", err)
	}
	if ok {
		t.Fatalf("expected ok=false when both tiers return empty results, got result=%+v", result)
	}
}
