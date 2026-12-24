package icghttp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	icghttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/icg"
)

// policyAddStub records the added policy; the embedded nil ICGSvc makes any other call fail loudly.
type policyAddStub struct {
	icghttp.ICGSvc
	added []icg.Policy
}

func (s *policyAddStub) AddPolicy(_ context.Context, p icg.Policy) error {
	s.added = append(s.added, p)
	return nil
}

func postPolicyAdd(t *testing.T, stub *policyAddStub, body string) map[string]any {
	t.Helper()
	mux := http.NewServeMux()
	icghttp.NewICGHandlers(stub, "boot").Register(mux)
	req := httptest.NewRequest("POST", "/tools/icg.policy-add", strings.NewReader(body))
	req.Header.Set("X-Ukar-Workspace", "W1")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode body %s: %v", rec.Body.String(), err)
	}
	return out
}

// TestPolicyAddWarnsAndNeverRefuses proves that a rule that cannot be evaluated is still added, with warnings.
func TestPolicyAddWarnsAndNeverRefuses(t *testing.T) {
	stub := &policyAddStub{}
	out := postPolicyAdd(t, stub, `{"id":"p1","domain":"iam","severity":"violation","rule":{"check":"must_be_encrypted"}}`)
	if len(stub.added) != 1 || out["ack"] != true {
		t.Fatalf("the policy must be added, got %v and %s", stub.added, out)
	}
	warnings, _ := out["warnings"].([]any)
	if len(warnings) != 1 || warnings[0].(map[string]any)["kind"] != "unknown_check" || warnings[0].(map[string]any)["status"] != "not_evaluated" {
		t.Fatalf("want one unknown_check warning, got %v", out["warnings"])
	}

	clean := postPolicyAdd(t, &policyAddStub{}, `{"id":"p2","domain":"iam","severity":"violation","rule":{"check":"must_have_relation","must_have_relation":"uses"}}`)
	if _, ok := clean["warnings"]; ok {
		t.Fatalf("a sound rule must give no warnings key, got %v", clean)
	}
}
