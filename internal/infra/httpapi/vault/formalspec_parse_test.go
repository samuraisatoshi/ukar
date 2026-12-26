package vaulthttp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/tlcrs"
)

const (
	goodInlineSpec = "---- MODULE good ----\nEXTENDS Naturals\nVARIABLE x\nInit == x = 0\nNext == x' = x + 1\n====\n"
	badInlineSpec  = "---- MODULE bad ----\nEXTENDS Naturals\nVARIABLE x\nInit == x = \nNext == x' = x + 1\n====\n"
)

func specBody(id string) string {
	raw, _ := json.Marshal(map[string]any{"id": id, "title": "T", "properties": []string{"P"}, "constraints": []string{"P holds"}})
	return string(raw)
}

func callFormalSpec(h *FormalSpecHandlers, tool, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tools/formal-spec."+tool, strings.NewReader(body))
	if tool == "validate" {
		h.handleValidate(rec, req)
	} else {
		h.handleAnalyze(rec, req)
	}
	return rec
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return body
}

func TestHandleValidate_InlineSpec_ValidWithTheEngine(t *testing.T) {
	h := NewFormalSpecHandlers(fakeEngine(t, "exit 0"))
	rec := callFormalSpec(h, "validate", specBody(goodInlineSpec))
	if rec.Code != http.StatusOK || decodeBody(t, rec)["valid"] != true {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandleValidate_InlineSpec_InvalidKeepsTheEngineMessage(t *testing.T) {
	h := NewFormalSpecHandlers(fakeEngine(t, "echo '***Parse Error***'\nexit 150"))
	rec := callFormalSpec(h, "validate", specBody(badInlineSpec))
	body := decodeBody(t, rec)
	if rec.Code != http.StatusOK || body["valid"] != false || !strings.Contains(rec.Body.String(), "***Parse Error***") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandleValidate_InlineSpec_NoEngineIs424NotASkip(t *testing.T) {
	rec := callFormalSpec(NewFormalSpecHandlers(nil), "validate", specBody(goodInlineSpec))
	if rec.Code != http.StatusFailedDependency || !strings.Contains(rec.Body.String(), "no model checker is configured") {
		t.Fatalf("status = %d body = %s, want 424 with the reason", rec.Code, rec.Body.String())
	}
}

func TestHandleValidate_InlineSpec_MissingBinaryIs424WithTheInstallPath(t *testing.T) {
	h := NewFormalSpecHandlers(tlcrs.NewRunner(filepath.Join(t.TempDir(), "absent")))
	rec := callFormalSpec(h, "validate", specBody(goodInlineSpec))
	if rec.Code != http.StatusFailedDependency || !strings.Contains(rec.Body.String(), tlcrs.EnvBin) {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandleValidate_StructuralSpecNeedsNoEngine(t *testing.T) {
	rec := callFormalSpec(NewFormalSpecHandlers(nil), "validate", specBody("CD-1"))
	body := decodeBody(t, rec)
	if rec.Code != http.StatusOK || body["valid"] != true {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "tla binary") {
		t.Fatalf("the old tla binary text is back: %s", rec.Body.String())
	}
}

func TestHandleAnalyze_InlineSpec_ValidAddsASuggestion(t *testing.T) {
	h := NewFormalSpecHandlers(fakeEngine(t, "exit 0"))
	rec := callFormalSpec(h, "analyze", specBody(goodInlineSpec))
	body := decodeBody(t, rec)
	if rec.Code != http.StatusOK || body["complete"] != true || !strings.Contains(rec.Body.String(), "tlc-rs: the spec parses") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandleAnalyze_InlineSpec_InvalidIsMissingAndIncomplete(t *testing.T) {
	h := NewFormalSpecHandlers(fakeEngine(t, "echo '***Parse Error***'\nexit 150"))
	rec := callFormalSpec(h, "analyze", specBody(badInlineSpec))
	body := decodeBody(t, rec)
	if rec.Code != http.StatusOK || body["complete"] != false || !strings.Contains(rec.Body.String(), "tlc-rs: ***Parse Error***") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandleAnalyze_InlineSpec_NoEngineIs424(t *testing.T) {
	rec := callFormalSpec(NewFormalSpecHandlers(nil), "analyze", specBody(goodInlineSpec))
	if rec.Code != http.StatusFailedDependency {
		t.Fatalf("status = %d body = %s, want 424", rec.Code, rec.Body.String())
	}
}

func TestHandleAnalyze_StructuralSpecNeedsNoEngine(t *testing.T) {
	rec := callFormalSpec(NewFormalSpecHandlers(nil), "analyze", specBody("CD-1"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandleValidate_RealEngine_GoodAndBadSpec(t *testing.T) {
	h := NewFormalSpecHandlers(realEngine(t))
	if body := decodeBody(t, callFormalSpec(h, "validate", specBody(goodInlineSpec))); body["valid"] != true {
		t.Fatalf("good spec: %v", body)
	}
	body := decodeBody(t, callFormalSpec(h, "validate", specBody(badInlineSpec)))
	if body["valid"] != false || !strings.Contains(body["errors"].([]any)[0].(string), "Parse Error") {
		t.Fatalf("bad spec: %v", body)
	}
}

func TestHandleValidate_RealEngine_RepoSpecCD669IsValid(t *testing.T) {
	h := NewFormalSpecHandlers(realEngine(t))
	raw, err := os.ReadFile(filepath.Join(repoRoot, "internal", "infra", "httpapi", "vault", "testdata", "simple_counter", "spec.tla"))
	if err != nil {
		t.Fatalf("read spec: %v", err)
	}
	if body := decodeBody(t, callFormalSpec(h, "validate", specBody(string(raw)))); body["valid"] != true {
		t.Fatalf("simple_counter spec: %v", body)
	}
}
